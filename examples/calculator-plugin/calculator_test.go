package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCalculate(t *testing.T) {
	tests := []struct {
		input string
		want  string
		err   error
	}{
		{input: "0", want: "0"},
		{input: " 0.1 + .2 ", want: "0.3"},
		{input: "2 + 3 × 4", want: "14"},
		{input: "(2 + 3) * 4", want: "20"},
		{input: "−(2.5 - 1) ÷ +.5", want: "-3"},
		{input: "8/4/2", want: "1"},
		{input: "7-2-1", want: "4"},
		{input: "010 + 09 + 2.", want: "21"},
		{input: "9007199254740993 + 1", want: "9007199254740994"},
		{input: "2/3", want: "0.666666666667"},
		{input: "(1/3) * 3", want: "1"},
		{input: "-1/9999999999999", want: "0"},
		{input: "1/(2-2)", err: errDivideByZero},
		{input: "", err: errEmpty},
		{input: " \t ", err: errEmpty},
		{input: "1 2", err: errSyntax},
		{input: "(1+2", err: errSyntax},
		{input: "1+", err: errSyntax},
		{input: "()", err: errSyntax},
		{input: ".", err: errSyntax},
		{input: "2(3+4)", err: errSyntax},
		{input: "1e3", err: errSyntax},
		{input: "1\x00", err: errSyntax},
		{input: "-" + strings.Repeat("0", maxExpressionLength), err: errTooLong},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got, err := calculate(tt.input)
			if got != tt.want || !errors.Is(err, tt.err) {
				t.Fatalf("calculate(%q) = %q, %v; want %q, %v", tt.input, got, err, tt.want, tt.err)
			}
		})
	}
}

func TestCalculatorHandler(t *testing.T) {
	app := handler("calculator")
	health := httptest.NewRecorder()
	app.ServeHTTP(health, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if health.Code != http.StatusOK || health.Header().Get("X-Plugin-Id") != "calculator" {
		t.Fatalf("health check: status %d, headers %v", health.Code, health.Header())
	}
	for _, tt := range []struct {
		body string
		code int
		want string
	}{
		{`{"expression":"4 * (3+2)"}`, http.StatusOK, "20"},
		{`{"expression":"1/0"}`, http.StatusUnprocessableEntity, errDivideByZero.Error()},
		{`{"expression":"   "}`, http.StatusUnprocessableEntity, errEmpty.Error()},
		{`{"expression":null}`, http.StatusBadRequest, "请求必须包含字符串类型的 expression"},
		{`{"expression":6}`, http.StatusBadRequest, "请求必须包含字符串类型的 expression"},
		{`{"expression":"1"} {}`, http.StatusBadRequest, "请求必须包含字符串类型的 expression"},
		{`{"expression":"1","unexpected":true}`, http.StatusBadRequest, "请求必须包含字符串类型的 expression"},
		{`{"expression":"` + strings.Repeat("0", 4096) + `"}`, http.StatusBadRequest, "请求必须包含字符串类型的 expression"},
	} {
		w := httptest.NewRecorder()
		app.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/calculate", strings.NewReader(tt.body)))
		key := "error"
		if tt.code == http.StatusOK {
			key = "result"
		}
		var data map[string]string
		if err := json.Unmarshal(w.Body.Bytes(), &data); err != nil || w.Code != tt.code || data[key] != tt.want {
			t.Fatalf("POST /calculate: %d %q, want %d %s %q", w.Code, w.Body, tt.code, key, tt.want)
		}
	}
}
