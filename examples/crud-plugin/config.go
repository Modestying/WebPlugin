package main

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
)

//go:embed dbconfig.json
var configFile embed.FS

type dbConfig struct {
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Username string `json:"username"`
	Password string `json:"password"`
	Database string `json:"database"`
	TLS      bool   `json:"tls"`
}

func (c dbConfig) target() string {
	return net.JoinHostPort(c.Host, strconv.Itoa(c.Port)) + "/" + c.Database
}

var hostnameLabel = regexp.MustCompile(`^[[:alnum:]]([[:alnum:]-]{0,61}[[:alnum:]])?$`)

func loadConfig() (dbConfig, error) {
	data, err := configFile.ReadFile("dbconfig.json")
	if err != nil {
		return dbConfig{}, err
	}
	return parseConfig(data)
}

func parseConfig(data []byte) (dbConfig, error) {
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.DisallowUnknownFields()
	var config dbConfig
	if err := decoder.Decode(&config); err != nil || decoder.More() {
		return dbConfig{}, errors.New("dbconfig.json 必须是包含 host、port、username、password、database 和 tls 的 JSON 对象")
	}
	config.Host = strings.TrimSpace(config.Host)
	config.Database = strings.TrimSpace(config.Database)
	host, err := normalizeHost(config.Host)
	if err != nil {
		return dbConfig{}, err
	}
	config.Host = host
	if err := validateTarget(config); err != nil {
		return dbConfig{}, err
	}
	return config, nil
}

func normalizeHost(host string) (string, error) {
	if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		addr, err := netip.ParseAddr(host[1 : len(host)-1])
		if err != nil || !addr.Is6() {
			return "", errors.New("dbconfig.json 中的 host 无效")
		}
		return addr.String(), nil
	}
	return host, nil
}

func validateTarget(config dbConfig) error {
	host := config.Host
	if _, err := netip.ParseAddr(host); err != nil {
		if host == "" || len(host) > 253 {
			return errors.New("dbconfig.json 中的 host 无效")
		}
		for _, label := range strings.Split(strings.TrimSuffix(host, "."), ".") {
			if !hostnameLabel.MatchString(label) {
				return errors.New("dbconfig.json 的 host 只能是主机名或 IP，端口请写在 port")
			}
		}
	}
	if config.Port < 1 || config.Port > 65535 {
		return errors.New("dbconfig.json 中的 port 必须在 1 到 65535 之间")
	}
	if strings.TrimSpace(config.Username) == "" || strings.ContainsRune(config.Username, 0) || strings.ContainsRune(config.Password, 0) {
		return errors.New("dbconfig.json 中的账号无效")
	}
	if config.Database == "" || len(config.Database) > 64 || strings.ContainsAny(config.Database, "./\\") || strings.ContainsRune(config.Database, 0) {
		return errors.New("dbconfig.json 中的 database 无效")
	}
	return nil
}

func (config dbConfig) mysql() *mysql.Config {
	settings := mysql.NewConfig()
	settings.User, settings.Passwd, settings.DBName = config.Username, config.Password, config.Database
	settings.Net, settings.Addr = "tcp", net.JoinHostPort(config.Host, strconv.Itoa(config.Port))
	settings.Timeout = 3 * time.Second
	settings.ReadTimeout = 5 * time.Second
	settings.WriteTimeout = 3 * time.Second
	settings.ParseTime = true
	if config.TLS {
		settings.TLSConfig = "true"
	}
	return settings
}

func configError(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("嵌入的数据库配置无效: %w", err)
}
