package converter

import (
	"errors"
	"strings"
)

// Argv builds the child-process argument vector from one legacy ffmpeg/gs argument STRING
// (docs/00 §11: "the argument vector built by converter.Argv"). The legacy C# engine handed a
// single command-line string to CreateProcessW and let the Windows command-line parser split it;
// the custom-command preset setting is inserted into that string VERBATIM (docs/01 §3.6), so the
// port must tokenize with the exact same rules, otherwise a preset written for the C# app would
// encode differently. Those rules are CommandLineToArgvW / the MSVC CRT parser:
//
//   - Whitespace (space/tab) separates arguments outside quotes.
//   - A double quote toggles quoting EXCEPT when preceded by an odd number of backslashes, where
//     each pair of backslashes collapses to one literal backslash and the remaining single
//     backslash makes the quote literal ("literal quote").
//   - Backslashes are literal unless they precede a double quote (2n backslashes -> n, an
//     odd run before a closing quote additionally emits n backslashes and the quote becomes a
//     literal, not a delimiter).
//   - A trailing backslash run before end-of-input emits as-is.
//
// Empty input yields an empty vector. Quoted empty segments ("\"\"") yield one empty argument,
// matching the Windows parser; ffmpeg receives "" exactly like it did from the C# app.
//
// The result excludes the executable path (callers set cmd.Args = append([]string{exe}, argv...)).
func Argv(commandLine string) ([]string, error) {
	var (
		args    []string
		cur     strings.Builder
		inArg   bool // an argument (possibly empty) has been opened
		inQuote bool
	)
	i := 0
	for i < len(commandLine) {
		c := commandLine[i]

		switch c {
		case '\\':
			// Count the backslash run.
			nslash := 0
			for i+nslash < len(commandLine) && commandLine[i+nslash] == '\\' {
				nslash++
			}
			if i+nslash < len(commandLine) && commandLine[i+nslash] == '"' {
				// Backslashes before a quote: half of them are literal, the quote is special
				// (odd run -> literal quote char, even run -> delimiter toggle).
				cur.WriteString(strings.Repeat("\\", nslash/2))
				if nslash%2 == 1 {
					// Odd run: this quote is escaped, it joins the argument literally.
					cur.WriteByte('"')
					inArg = true
				} else if !inQuote {
					// Even run outside quotes: the quote opens quoting.
					inQuote = true
					inArg = true
				} else {
					// Even run inside quotes: the quote closes quoting.
					inQuote = false
					inArg = true
				}
				i += nslash + 1
			} else {
				// Backslashes not followed by a quote are literal.
				cur.WriteString(strings.Repeat("\\", nslash))
				inArg = true
				i += nslash
			}
		case '"':
			if inQuote {
				inQuote = false
			} else {
				inQuote = true
			}
			inArg = true
			i++
		case ' ', '\t':
			if inQuote {
				cur.WriteByte(c)
				i++
				continue
			}
			if inArg {
				args = append(args, cur.String())
				cur.Reset()
				inArg = false
			}
			i++
		default:
			// Copy raw bytes; UTF-8 continuation bytes (>= 0x80) can never be a separator, a
			// quote or a backslash, so byte-wise copying is exact for Thai/CJK/emoji paths.
			cur.WriteByte(c)
			inArg = true
			i++
		}
	}
	if inArg {
		args = append(args, cur.String())
	}
	if inQuote {
		// Windows still parses an unterminated quote (everything up to end of input joins one
		// argument); we follow that, but flag the malformed line so callers can log it.
		return args, errors.New("unbalanced quote in command line")
	}
	return args, nil
}
