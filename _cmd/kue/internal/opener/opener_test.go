package opener

import (
	"reflect"
	"testing"
)

func TestSplitCommand(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want []string
	}{
		{"empty", "", nil},
		{"whitespace only", "   ", nil},
		{"single word", "explorer", []string{"explorer"}},
		{"simple whitespace split", "code -g", []string{"code", "-g"}},
		{"quoted path with argument", `"C:\Program Files\VSCode\Code.exe" -g`, []string{`C:\Program Files\VSCode\Code.exe`, "-g"}},
		{"quoted path alone", `"C:\Program Files\VSCode\Code.exe"`, []string{`C:\Program Files\VSCode\Code.exe`}},
		{"repeated whitespace between words", "a    b   c", []string{"a", "b", "c"}},
		{"leading and trailing whitespace", "  a b  ", []string{"a", "b"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := splitCommand(tt.in)
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("splitCommand(%q) = %#v, want %#v", tt.in, got, tt.want)
			}
		})
	}
}

func TestDefaultCommand(t *testing.T) {
	tests := []struct {
		goos string
		want string
	}{
		{"windows", "explorer"},
		{"darwin", "open"},
		{"linux", "xdg-open"},
		{"freebsd", "xdg-open"},
	}
	for _, tt := range tests {
		t.Run(tt.goos, func(t *testing.T) {
			if got := defaultCommand(tt.goos); got != tt.want {
				t.Fatalf("defaultCommand(%q) = %q, want %q", tt.goos, got, tt.want)
			}
		})
	}
}
