package plugins

import "testing"

func TestNormalizeConfig(t *testing.T) {
	fields := []ConfigField{
		{Key: "address", Label: "服务器地址", Type: "url", Required: true},
		{Key: "secret", Label: "密钥", Type: "secret", Required: true},
	}
	got, err := NormalizeConfig(fields, map[string]string{
		"address": " https://wechat.example/callback ",
		"secret":  " top secret ",
	})
	if err != nil || got["address"] != "https://wechat.example/callback" || got["secret"] != " top secret " {
		t.Fatalf("NormalizeConfig = %#v, %v", got, err)
	}
	for _, input := range []map[string]string{
		{"address": "https://ok.example", "token": "extra"},
		{"address": "ftp://files.example", "secret": "key"},
		{"address": "https://ok.example"},
		{"secret": "key"},
	} {
		if _, err := NormalizeConfig(fields, input); err == nil {
			t.Fatalf("accepted invalid config %#v", input)
		}
	}
	if err := validateConfigFields([]ConfigField{{Key: "Secret", Label: "密钥", Type: "secret"}}); err == nil {
		t.Fatal("accepted an invalid configuration key")
	}
}
