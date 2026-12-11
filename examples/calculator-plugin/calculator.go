package main

import (
	"errors"
	"math/big"
	"strings"
)

const maxExpressionLength = 256

var (
	errEmpty        = errors.New("请输入算式")
	errTooLong      = errors.New("算式最多 256 字符")
	errSyntax       = errors.New("算式格式不正确，支持数字、小数、括号和 + − × ÷")
	errDivideByZero = errors.New("不能除以零")
	operators       = strings.NewReplacer("−", "-", "×", "*", "÷", "/")
)

func calculate(expression string) (string, error) {
	expression = operators.Replace(expression)
	if len(expression) > maxExpressionLength {
		return "", errTooLong
	}
	p := parser{input: expression}
	p.peek()
	if p.pos == len(p.input) {
		return "", errEmpty
	}
	value, err := p.expression()
	if err != nil {
		return "", err
	}
	p.peek() // Skip any trailing whitespace.
	if p.pos != len(p.input) {
		return "", errSyntax
	}
	text := strings.TrimRight(strings.TrimRight(value.FloatString(12), "0"), ".")
	if text == "-0" {
		text = "0"
	}
	return text, nil
}

type parser struct {
	input string
	pos   int
}

func (p *parser) peek() byte {
	for p.pos < len(p.input) {
		switch c := p.input[p.pos]; c {
		case ' ', '\t', '\n', '\r':
			p.pos++
		default:
			return c
		}
	}
	return 0
}

func (p *parser) expression() (*big.Rat, error) {
	result, err := p.term()
	if err != nil {
		return nil, err
	}
	for op := p.peek(); op == '+' || op == '-'; op = p.peek() {
		p.pos++
		right, err := p.term()
		if err != nil {
			return nil, err
		}
		if op == '+' {
			result.Add(result, right)
		} else {
			result.Sub(result, right)
		}
	}
	return result, nil
}

func (p *parser) term() (*big.Rat, error) {
	result, err := p.factor()
	if err != nil {
		return nil, err
	}
	for op := p.peek(); op == '*' || op == '/'; op = p.peek() {
		p.pos++
		right, err := p.factor()
		if err != nil {
			return nil, err
		}
		if op == '*' {
			result.Mul(result, right)
		} else if right.Sign() == 0 {
			return nil, errDivideByZero
		} else {
			result.Quo(result, right)
		}
	}
	return result, nil
}

func (p *parser) factor() (*big.Rat, error) {
	switch p.peek() {
	case '+', '-':
		negative := p.input[p.pos] == '-'
		p.pos++
		value, err := p.factor()
		if err == nil && negative {
			value.Neg(value)
		}
		return value, err
	case '(':
		p.pos++
		value, err := p.expression()
		if err != nil {
			return nil, err
		}
		if p.peek() != ')' {
			return nil, errSyntax
		}
		p.pos++
		return value, nil
	default:
		return p.number()
	}
}

func (p *parser) number() (*big.Rat, error) {
	start := p.pos
	p.digits()
	if p.pos < len(p.input) && p.input[p.pos] == '.' {
		p.pos++
		p.digits()
	}
	value, ok := new(big.Rat).SetString(p.input[start:p.pos])
	if !ok {
		return nil, errSyntax
	}
	return value, nil
}

func (p *parser) digits() {
	for p.pos < len(p.input) && p.input[p.pos] >= '0' && p.input[p.pos] <= '9' {
		p.pos++
	}
}
