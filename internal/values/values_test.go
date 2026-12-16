package values

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestDisplayable(t *testing.T) {
	tests := []struct {
		name   string
		in     []byte
		want   string
		wantOK bool
	}{
		{"plain", []byte("hunter2"), "hunter2", true},
		{"keeps newline and tab", []byte("a\tb\nc"), "a\tb\nc", true},
		{"escape sequence neutralised", []byte("x\x1b[2Jy"), "x�[2Jy", true},
		{"C1 control neutralised", []byte("x\u009by"), "x�y", true},
		{"carriage return neutralised", []byte("a\rb"), "a�b", true},
		{"binary", []byte{0xff, 0xfe, 0x00}, "", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := Displayable(tc.in)
			if got != tc.want || ok != tc.wantOK {
				t.Errorf("Displayable(%q) = %q, %v; want %q, %v", tc.in, got, ok, tc.want, tc.wantOK)
			}
		})
	}
}

func TestZero(t *testing.T) {
	b := []byte("secret")
	Zero(b)
	if strings.Trim(string(b), "\x00") != "" {
		t.Errorf("not zeroed: %q", b)
	}
}

func TestGroup(t *testing.T) {
	got := Group(
		[]string{"dev", "staging", "prod", "qa"},
		[][]byte{[]byte("a"), []byte("b"), []byte("a"), []byte("c")},
	)
	want := [][]string{{"dev", "prod"}, {"staging"}, {"qa"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Group = %v, want %v", got, want)
	}
	if got := Group(nil, nil); len(got) != 0 {
		t.Errorf("Group(nil) = %v", got)
	}
}

func TestKeys(t *testing.T) {
	tests := []struct {
		name    string
		in      string
		want    []string
		wantErr bool
	}{
		{name: "empty", in: "  \n", want: nil},
		{name: "json object", in: `{"b": 1, "a": {"nested": true}}`, want: []string{"a", "b"}},
		{name: "json not object", in: `["a"]`, wantErr: true},
		{name: "broken json", in: `{"a": `, wantErr: true},
		{
			name: "dotenv",
			in:   "# comment\nexport FOO=1\n\nBAR = two\nFOO=again\r\nbaz.qux-1=x\n",
			want: []string{"BAR", "FOO", "baz.qux-1"},
		},
		{name: "dotenv multi-line quoted", in: "A=\"line1\nline2 \\\" still\nend\"\nB='x\ny'\nC=3", want: []string{"A", "B", "C"}},
		{name: "dotenv quoted one line", in: `A="has = sign"` + "\nB=2", want: []string{"A", "B"}},
		{name: "unterminated quote", in: "A=\"open\nB=2", wantErr: true},
		{name: "plain secret", in: "sk_live_abc123", wantErr: true},
		{name: "bad key", in: "1BAD=x", wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Keys([]byte(tc.in))
			if tc.wantErr {
				if !errors.Is(err, ErrNotKeyValue) {
					t.Fatalf("err = %v, want ErrNotKeyValue", err)
				}
				return
			}
			if err != nil || !reflect.DeepEqual(got, tc.want) {
				t.Errorf("Keys = %v, %v; want %v", got, err, tc.want)
			}
		})
	}
}

func TestKeysErrorNeverQuotesInput(t *testing.T) {
	_, err := Keys([]byte(`{"password": "hunter2"`))
	if err == nil || strings.Contains(err.Error(), "hunter2") || strings.Contains(err.Error(), "password") {
		t.Errorf("error leaks input: %v", err)
	}
}
