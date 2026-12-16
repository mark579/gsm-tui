// Package values holds the logic that inspects secret values: making them safe
// to display, comparing them, and listing the keys of dotenv or JSON
// documents. Nothing here logs a value or puts one in an error.
package values

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Displayable returns v as text safe to print in a terminal, or ok=false if v
// is not valid UTF-8 (binary values are never displayed). Control characters
// other than newline and tab become U+FFFD so a value cannot inject escape
// sequences.
func Displayable(v []byte) (text string, ok bool) {
	if !utf8.Valid(v) {
		return "", false
	}
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		if unicode.IsControl(r) {
			return utf8.RuneError
		}
		return r
	}, string(v)), true
}

// Zero overwrites b. Best effort: copies made elsewhere (e.g. strings built
// for display) are left to the garbage collector.
func Zero(b []byte) {
	for i := range b {
		b[i] = 0
	}
}

// Group partitions names by equal values, keeping the order in which each
// group first appears. vals[i] belongs to names[i].
func Group(names []string, vals [][]byte) [][]string {
	index := map[[sha256.Size]byte]int{}
	var groups [][]string
	for i, v := range vals {
		sum := sha256.Sum256(v)
		g, ok := index[sum]
		if !ok {
			g = len(groups)
			index[sum] = g
			groups = append(groups, nil)
		}
		groups[g] = append(groups[g], names[i])
	}
	return groups
}

// ErrNotKeyValue reports a value that is neither a JSON object nor dotenv. It
// deliberately carries no detail, since parser messages can quote the input.
var ErrNotKeyValue = errors.New("not JSON or dotenv")

var dotenvKey = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]*$`)

// Keys returns the sorted top-level keys of v, read as a JSON object or else
// as dotenv. An empty value has no keys.
func Keys(v []byte) ([]string, error) {
	trimmed := bytes.TrimSpace(v)
	if len(trimmed) == 0 {
		return nil, nil
	}
	if trimmed[0] == '{' {
		var obj map[string]json.RawMessage
		if json.Unmarshal(trimmed, &obj) != nil {
			return nil, ErrNotKeyValue
		}
		keys := make([]string, 0, len(obj))
		for k := range obj {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		return keys, nil
	}
	return dotenvKeys(string(v))
}

// dotenvKeys accepts lines of KEY=value, optional "export ", blank lines and
// # comments. A double- or single-quoted value may span lines.
func dotenvKeys(s string) ([]string, error) {
	seen := map[string]bool{}
	lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		k, val, ok := strings.Cut(line, "=")
		k = strings.TrimSpace(k)
		if !ok || !dotenvKey.MatchString(k) {
			return nil, ErrNotKeyValue
		}
		seen[k] = true
		val = strings.TrimSpace(val)
		if q := quote(val); q != 0 && !closed(val[1:], q) {
			for i++; i < len(lines) && !closed(lines[i], q); i++ {
			}
			if i == len(lines) {
				return nil, ErrNotKeyValue // unterminated quote
			}
		}
	}
	keys := make([]string, 0, len(seen))
	for k := range seen {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys, nil
}

func quote(val string) byte {
	if val != "" && (val[0] == '"' || val[0] == '\'') {
		return val[0]
	}
	return 0
}

// closed reports whether s contains an unescaped closing quote q.
func closed(s string, q byte) bool {
	for i := 0; i < len(s); i++ {
		switch {
		case s[i] == '\\' && q == '"':
			i++ // skip the escaped character
		case s[i] == q:
			return true
		}
	}
	return false
}
