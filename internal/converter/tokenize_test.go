package converter

import (
	"reflect"
	"testing"
)

func TestArgvBasics(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want []string
	}{
		{"simple", `-n -progress pipe:1`, []string{"-n", "-progress", "pipe:1"}},
		{"quoted spaces", `-i "D:\Songs\my song.wav" -ac 2`,
			[]string{"-i", `D:\Songs\my song.wav`, "-ac", "2"}},
		{"quoted filter", `-vf "scale=trunc(iw*2/2)*2,format=yuv420p"`,
			[]string{"-vf", "scale=trunc(iw*2/2)*2,format=yuv420p"}},
		{"double space collapses", `a  b`, []string{"a", "b"}},
		{"empty line", ``, nil},
		{"quoted empty", `-vf ""`, []string{"-vf", ""}},
		{"tab separator", "a\tb", []string{"a", "b"}},
		{"thai path", `-i "D:\เพลงไทย\เพลง (2).mp3"`,
			[]string{"-i", `D:\เพลงไทย\เพลง (2).mp3`}},
	}
	for _, c := range cases {
		got, err := Argv(c.in)
		if err != nil {
			t.Errorf("%s: err %v", c.name, err)
			continue
		}
		if len(c.want) == 0 && len(got) == 0 {
			continue
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: Argv(%q) = %#v want %#v", c.name, c.in, got, c.want)
		}
	}
}

func TestArgvBackslashQuoteRules(t *testing.T) {
	// Exact CommandLineToArgvW semantics (docs/00 §11: the child must see what the legacy
	// string would have produced via CreateProcessW):
	//   `x\"y`            odd run  → 0 backslashes + literal quote → `x"y`
	//   `\\a`             runs not before a quote are LITERAL      → `\\a`
	//   `\"x\"`           literal quotes inside                    → `"x"`
	//   `"a\\"b`          even run + quote closes, then b joins    → `a\b`
	//   `"a\\\\"b`        4→2 backslashes, closes, joins           → `a\\b`
	//   `"unterminated`   parser still yields the text, warning err
	cases := []struct {
		in   string
		want []string
	}{
		{`x\"y`, []string{`x"y`}},
		{`\\a`, []string{`\\a`}},
		{`\"x\"`, []string{`"x"`}},
		{`x\"y"z`, []string{`x"yz`}},
		{`"a\""`, []string{`a"`}},
		{`"a\\"b`, []string{`a\b`}},
		{`"a\\\\"b`, []string{`a\\b`}},
		{`"unterminated`, []string{"unterminated"}},
	}
	for _, c := range cases {
		got, _ := Argv(c.in) // the unterminated case returns a deliberate warning error
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("Argv(%q) = %#v want %#v", c.in, got, c.want)
		}
	}
}

func TestArgvUnbalancedQuoteError(t *testing.T) {
	toks, err := Argv(`-i "D:\x`)
	if err == nil {
		t.Fatal("unbalanced quote must report the error while returning best-effort tokens")
	}
	if !reflect.DeepEqual(toks, []string{"-i", `D:\x`}) {
		t.Errorf("tokens = %#v", toks)
	}
}

func TestArgvRealGifLine(t *testing.T) {
	line := `-n -progress pipe:1 -i "C:\Users\a b\เพลง.gif" -vf "fps=15,palettegen" "C:\Windows\Temp\เพลง.gif - palette.png"`
	argv, err := Argv(line)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"-n", "-progress", "pipe:1", "-i", `C:\Users\a b\เพลง.gif`,
		"-vf", "fps=15,palettegen", `C:\Windows\Temp\เพลง.gif - palette.png`}
	if !reflect.DeepEqual(argv, want) {
		t.Fatalf("\n got %#v\nwant %#v", argv, want)
	}
}
