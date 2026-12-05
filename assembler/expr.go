package assembler

import (
	"fmt"
	"strconv"
	"strings"
)

// parseImmediate strips a single required leading '#' and evaluates the
// constant/symbol expression.
func (asm *assembler) parseImmediate(s string) (int64, error) {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, "#") {
		return 0, fmt.Errorf("expected immediate operand starting with '#': %s", s)
	}
	return asm.parseConstant(s[1:])
}

// parseConstant evaluates a constant or symbol expression (supporting literals,
// symbols/labels, unary +/-, and binary +/-) to int64. It does not strip '#'.
func (asm *assembler) parseConstant(s string) (int64, error) {
	p := exprParser{
		asm: asm,
		src: strings.TrimSpace(s),
	}
	if p.src == "" {
		return 0, fmt.Errorf("empty constant expression")
	}
	val, err := p.parseAddSub()
	if err != nil {
		return 0, err
	}
	p.skipSpaces()
	if p.pos != len(p.src) {
		return 0, fmt.Errorf("invalid constant expression: %s", s)
	}
	return val, nil
}

type exprParser struct {
	asm *assembler
	src string
	pos int
}

func (p *exprParser) skipSpaces() {
	for p.pos < len(p.src) && (p.src[p.pos] == ' ' || p.src[p.pos] == '\t') {
		p.pos++
	}
}

func (p *exprParser) parseAddSub() (int64, error) {
	val, err := p.parseUnary()
	if err != nil {
		return 0, err
	}
	for {
		p.skipSpaces()
		if p.pos >= len(p.src) {
			break
		}
		op := p.src[p.pos]
		if op != '+' && op != '-' {
			break
		}
		p.pos++
		rhs, err := p.parseUnary()
		if err != nil {
			return 0, err
		}
		if op == '+' {
			val += rhs
		} else {
			val -= rhs
		}
	}
	return val, nil
}

func (p *exprParser) parseUnary() (int64, error) {
	p.skipSpaces()
	if p.pos >= len(p.src) {
		return 0, fmt.Errorf("unexpected end of expression: %s", p.src)
	}
	neg := false
	if p.src[p.pos] == '-' {
		neg = true
		p.pos++
	} else if p.src[p.pos] == '+' {
		p.pos++
	}
	p.skipSpaces()
	// Reject chained unary signs like +-10 or --10.
	if p.pos < len(p.src) && (p.src[p.pos] == '+' || p.src[p.pos] == '-') {
		return 0, fmt.Errorf("invalid number format: %s", p.src)
	}
	val, err := p.parseAtom()
	if err != nil {
		return 0, err
	}
	if neg {
		return -val, nil
	}
	return val, nil
}

func (p *exprParser) parseAtom() (int64, error) {
	p.skipSpaces()
	if p.pos >= len(p.src) {
		return 0, fmt.Errorf("unexpected end of expression: %s", p.src)
	}
	ch := p.src[p.pos]

	// Character literal ('A', '\n', '\x41', '\101')
	if ch == '\'' {
		return p.parseCharLiteral()
	}

	// Hex literal $...
	if ch == '$' {
		p.pos++
		start := p.pos
		for p.pos < len(p.src) && isHexDigit(p.src[p.pos]) {
			p.pos++
		}
		if p.pos == start {
			return 0, fmt.Errorf("invalid hex number: %s", p.src)
		}
		return strconv.ParseInt(p.src[start:p.pos], 16, 64)
	}

	// Binary literal %...
	if ch == '%' {
		p.pos++
		start := p.pos
		for p.pos < len(p.src) && (p.src[p.pos] == '0' || p.src[p.pos] == '1') {
			p.pos++
		}
		if p.pos == start {
			return 0, fmt.Errorf("invalid binary number: %s", p.src)
		}
		return strconv.ParseInt(p.src[start:p.pos], 2, 64)
	}

	// 0x... hex literal or decimal literal
	if ch >= '0' && ch <= '9' {
		if ch == '0' && p.pos+1 < len(p.src) && (p.src[p.pos+1] == 'x' || p.src[p.pos+1] == 'X') {
			p.pos += 2
			start := p.pos
			for p.pos < len(p.src) && isHexDigit(p.src[p.pos]) {
				p.pos++
			}
			if p.pos == start {
				return 0, fmt.Errorf("invalid hex number: %s", p.src)
			}
			return strconv.ParseInt(p.src[start:p.pos], 16, 64)
		}
		start := p.pos
		for p.pos < len(p.src) && p.src[p.pos] >= '0' && p.src[p.pos] <= '9' {
			p.pos++
		}
		return strconv.ParseInt(p.src[start:p.pos], 10, 64)
	}

	// Identifier (EQU symbol or label)
	if isIdentStart(ch) {
		start := p.pos
		for p.pos < len(p.src) && isIdentChar(p.src[p.pos]) {
			p.pos++
		}
		name := strings.ToLower(p.src[start:p.pos])
		if p.asm != nil {
			if val, ok := p.asm.symbols[name]; ok {
				return val, nil
			}
			if addr, ok := p.asm.labels[name]; ok {
				return int64(addr), nil
			}
		}
		return 0, fmt.Errorf("undefined symbol: %s", p.src[start:p.pos])
	}

	return 0, fmt.Errorf("invalid number format: %s", p.src[p.pos:])
}

func (p *exprParser) parseCharLiteral() (int64, error) {
	start := p.pos
	p.pos++ // skip opening '\''
	var content strings.Builder
	escaped := false
	closed := false
	for p.pos < len(p.src) {
		c := p.src[p.pos]
		p.pos++
		if escaped {
			content.WriteByte(c)
			escaped = false
			continue
		}
		if c == '\\' {
			content.WriteByte(c)
			escaped = true
			continue
		}
		if c == '\'' {
			closed = true
			break
		}
		content.WriteByte(c)
	}
	if !closed {
		return 0, fmt.Errorf("unterminated character literal: %s", p.src[start:])
	}
	raw := content.String()
	if raw == "" {
		return 0, fmt.Errorf("empty character literal")
	}
	if raw[0] == '\\' {
		switch raw {
		case `\n`:
			return int64('\n'), nil
		case `\r`:
			return int64('\r'), nil
		case `\t`:
			return int64('\t'), nil
		case `\'`:
			return int64('\''), nil
		case `\"`:
			return int64('"'), nil
		case `\\`:
			return int64('\\'), nil
		}
		if len(raw) >= 3 && (raw[1] == 'x' || raw[1] == 'X') {
			v, err := strconv.ParseInt(raw[2:], 16, 64)
			if err != nil || v < 0 || v > 0xFF {
				return 0, fmt.Errorf("invalid hex escape in character literal: %s", p.src[start:p.pos])
			}
			return v, nil
		}
		if len(raw) >= 2 && len(raw) <= 4 {
			v, err := strconv.ParseInt(raw[1:], 8, 64)
			if err == nil && v >= 0 && v <= 0xFF {
				return v, nil
			}
		}
		return 0, fmt.Errorf("invalid escape sequence in character literal: %s", p.src[start:p.pos])
	}
	if len(raw) != 1 {
		return 0, fmt.Errorf("character literal must contain a single character: %s", p.src[start:p.pos])
	}
	return int64(raw[0]), nil
}

func isHexDigit(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}

func isIdentStart(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_'
}

func isIdentChar(c byte) bool {
	return isIdentStart(c) || (c >= '0' && c <= '9')
}

// exprUsesLabel reports whether any identifier in expr is a defined label.
func (asm *assembler) exprUsesLabel(expr string) bool {
	if asm == nil {
		return false
	}
	for i := 0; i < len(expr); {
		if expr[i] == '\'' {
			i++
			for i < len(expr) {
				if expr[i] == '\\' && i+1 < len(expr) {
					i += 2
					continue
				}
				if expr[i] == '\'' {
					i++
					break
				}
				i++
			}
			continue
		}
		if expr[i] == '$' || expr[i] == '%' {
			i++
			for i < len(expr) && isHexDigit(expr[i]) {
				i++
			}
			continue
		}
		if expr[i] == '0' && i+1 < len(expr) && (expr[i+1] == 'x' || expr[i+1] == 'X') {
			i += 2
			for i < len(expr) && isHexDigit(expr[i]) {
				i++
			}
			continue
		}
		if isIdentStart(expr[i]) {
			start := i
			for i < len(expr) && isIdentChar(expr[i]) {
				i++
			}
			name := strings.ToLower(expr[start:i])
			if _, ok := asm.labels[name]; ok {
				return true
			}
			continue
		}
		i++
	}
	return false
}
