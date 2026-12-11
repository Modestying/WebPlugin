package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/go-sql-driver/mysql"
)

type queryInput struct {
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Username string `json:"username"`
	Password string `json:"password"`
	Database string `json:"database"`
	Table    string `json:"table"`
	TLS      *bool  `json:"tls"`
}

type queryResult struct {
	Columns   []string    `json:"columns"`
	Rows      [][]*string `json:"rows"`
	Truncated bool        `json:"truncated"`
}

var hostnameLabel = regexp.MustCompile(`^[[:alnum:]]([[:alnum:]-]{0,61}[[:alnum:]])?$`)

func (input queryInput) config() (*mysql.Config, string, error) {
	host := strings.TrimSpace(input.Host)
	if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		addr, err := netip.ParseAddr(host[1 : len(host)-1])
		if err != nil || !addr.Is6() {
			return nil, "", errors.New("主机名或 IP 地址无效")
		}
		host = addr.String()
	}
	if _, err := netip.ParseAddr(host); err != nil {
		if len(host) > 253 {
			return nil, "", errors.New("主机名或 IP 地址无效")
		}
		for _, label := range strings.Split(strings.TrimSuffix(host, "."), ".") {
			if !hostnameLabel.MatchString(label) {
				return nil, "", errors.New("请输入主机名或 IP，端口请单独填写")
			}
		}
	}
	if input.Port < 1 || input.Port > 65535 {
		return nil, "", errors.New("端口必须在 1 到 65535 之间")
	}
	if strings.TrimSpace(input.Username) == "" || strings.ContainsRune(input.Username, 0) || strings.ContainsRune(input.Password, 0) {
		return nil, "", errors.New("请输入有效的数据库账号")
	}
	if !validName(input.Database) || !validName(input.Table) {
		return nil, "", errors.New("请分别填写库名和表名（各 1–64 字符，不含点或斜杠）")
	}

	config := mysql.NewConfig()
	config.User, config.Passwd, config.DBName = input.Username, input.Password, input.Database
	config.Net, config.Addr = "tcp", net.JoinHostPort(host, strconv.Itoa(input.Port))
	config.Timeout, config.ReadTimeout, config.WriteTimeout = 3*time.Second, 5*time.Second, 3*time.Second
	if input.TLS == nil || *input.TLS {
		config.TLSConfig = "true"
	}
	statement := "SELECT * FROM `" + strings.ReplaceAll(input.Table, "`", "``") + "` LIMIT 10"
	return config, statement, nil
}

func validName(name string) bool {
	if strings.TrimSpace(name) == "" || utf8.RuneCountInString(name) > 64 || strings.ContainsAny(name, "./\\") {
		return false
	}
	return strings.IndexFunc(name, unicode.IsControl) == -1
}

func queryRows(ctx context.Context, config *mysql.Config, statement string) (queryResult, error) {
	connector, err := mysql.NewConnector(config)
	if err != nil {
		return queryResult{}, err
	}
	db := sql.OpenDB(connector)
	defer db.Close()
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(0)
	rows, err := db.QueryContext(ctx, statement)
	if err != nil {
		return queryResult{}, err
	}
	defer rows.Close()
	columns, err := rows.Columns()
	if err != nil {
		return queryResult{}, err
	}
	result := queryResult{Columns: columns, Rows: make([][]*string, 0, 10)}
	values := make([]sql.RawBytes, len(columns))
	targets := make([]any, len(columns))
	for i := range values {
		targets[i] = &values[i]
	}
	budget := 128 << 10
	for rows.Next() {
		if err := rows.Scan(targets...); err != nil {
			return queryResult{}, err
		}
		row := make([]*string, len(columns))
		for i, value := range values {
			if value == nil {
				continue
			}
			preview, truncated := cellPreview(value, min(1024, budget))
			budget = max(0, budget-len(preview))
			result.Truncated = result.Truncated || truncated
			row[i] = &preview
		}
		result.Rows = append(result.Rows, row)
	}
	return result, rows.Err()
}

func cellPreview(data []byte, limit int) (string, bool) {
	if len(data) == 0 {
		return "", false
	}
	if utf8.Valid(data) && bytes.IndexByte(data, 0) < 0 {
		if len(data) <= limit {
			return string(data), false
		}
		n := max(0, limit-3)
		for n > 0 && !utf8.RuneStart(data[n]) {
			n--
		}
		return string(data[:n]) + "…", true
	}
	if limit >= 2 && len(data) <= (limit-2)/2 {
		return "0x" + hex.EncodeToString(data), false
	}
	if limit < 5 {
		return "…", true
	}
	return "0x" + hex.EncodeToString(data[:(limit-5)/2]) + "…", true
}

func friendlyQueryError(err error) string {
	var mysqlErr *mysql.MySQLError
	if errors.As(err, &mysqlErr) {
		switch mysqlErr.Number {
		case 1045:
			return "登录失败，请检查账号、密码和访问来源权限"
		case 1044, 1142, 1143:
			return "数据库账号没有读取权限"
		case 1049:
			return "数据库不存在，请检查库名"
		case 1146:
			return "表不存在，请检查表名"
		default:
			return fmt.Sprintf("MySQL 查询失败（错误码 %d）", mysqlErr.Number)
		}
	}
	var certErr *tls.CertificateVerificationError
	if errors.As(err, &certErr) || errors.Is(err, mysql.ErrNoTLS) {
		return "TLS 连接失败，请检查数据库的 TLS 配置和受信任证书"
	}
	var timeout net.Error
	if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &timeout) && timeout.Timeout()) {
		return "连接或查询超时，请检查地址和网络"
	}
	return "无法连接或读取数据库，请检查地址、账号和数据库状态"
}
