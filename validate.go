package ru

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Problem is one thing wrong with a value, named by its field path, such as "Workers[2].NISS".
type Problem struct {
	Field   string
	Message string
}

// Problems lists every problem found at once: Check and Write return it as their error.
type Problems []Problem

func (p Problems) Error() string {
	parts := make([]string, len(p))
	for i, x := range p {
		parts[i] = x.Field + ": " + x.Message
	}
	return strings.Join(parts, "; ")
}

// ValidNISS reports whether s is a Segurança Social identification number (NISS): eleven digits, the first 1
// (a person) or 2 (a legal person), the last a check digit. The check digit is 9 less the last digit of the
// sum of the first ten digits, each times its weight: 29, 23, 19, 17, 13, 11, 7, 5, 3 and 2.
func ValidNISS(s string) bool {
	if len(s) != 11 || (s[0] != '1' && s[0] != '2') {
		return false
	}
	sum := 0
	for i, weight := range [...]int{29, 23, 19, 17, 13, 11, 7, 5, 3, 2, 0} {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
		sum += int(s[i]-'0') * weight
	}
	return int(s[10]-'0') == 9-sum%10
}

type checker struct{ problems Problems }

func (c *checker) add(field, format string, args ...any) {
	c.problems = append(c.problems, Problem{field, fmt.Sprintf(format, args...)})
}

func (c *checker) err() error {
	if len(c.problems) == 0 {
		return nil
	}
	return c.problems
}

// text reports whether a required text is present and is one a file can hold, recording a problem when it is
// not. A control character, a line break among them, is never part of a name or a code.
func (c *checker) text(field, v string) bool {
	if strings.TrimSpace(v) == "" {
		c.add(field, "is required")
		return false
	}
	for _, r := range v {
		if unicode.IsControl(r) || r == utf8.RuneError || r == 0xFFFE || r == 0xFFFF {
			c.add(field, "has a character a file cannot hold")
			return false
		}
	}
	return true
}

// length checks a required text of min to max characters. Blanks at its ends do not count towards min.
func (c *checker) length(field, v string, min, max int) bool {
	if !c.text(field, v) {
		return false
	}
	if n := utf8.RuneCountInString(v); n > max || utf8.RuneCountInString(strings.TrimSpace(v)) < min {
		c.add(field, "has %d characters: the Relatório Único takes %d to %d", n, min, max)
		return false
	}
	return true
}

// code checks a code of a table: present, and in the table's list.
func (c *checker) code(field, v, table string, list []Code) bool {
	if !c.text(field, v) {
		return false
	}
	if _, ok := Find(list, v); !ok {
		c.add(field, "is not in the table %s", table)
		return false
	}
	return true
}

// answer checks a code of a table that has a code for unknown. The sheet "Campos de resposta obrigatória"
// makes the field compulsory under initiative 01, and under the others lets an employer who does not know
// answer with that code. by names what is at the employer's initiative, and is empty when nothing is.
func (c *checker) answer(field, v, table string, list []Code, by string) {
	if c.code(field, v, table, list) && by != "" && v == unknown[table] {
		c.add(field, "is %s, the code for unknown: %s is at the employer's initiative (%s), which asks for an answer", v, by, InitiativeEmployer)
	}
}
