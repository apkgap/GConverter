package pathutil

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/apkgap/gconverter/internal/domain"
)

// Render is PathHelpers.GenerateFilePathFromTemplate (PathHelpers.cs:142-216), ported
// statement-for-statement in the exact legacy order of operations (docs/02 § 5.1):
//
//  1. guard: empty input path → error carrying the legacy in-band text
//     "Invalid input file path (argument 0)." (domain.ErrInvalidInputPathArg) — the legacy
//     returned it as a string and let IsPathValid reject it later; the Go API surfaces it as an
//     error with the identical message.
//  2. input extension = GetExtension minus the dot. A path WITHOUT any dot made C# throw in
//     Substring(1) (ArgumentOutOfRangeException, PathHelpers.cs:149) → here a distinct error.
//     ".bashrc" keeps the legacy quirk: extension = the whole name.
//  3. stem path = input minus ".ext".
//  4. output extension = OutputType name lowercased (enum name, NEVER from the template).
//  5. empty template → stem + "." + outputExtension.
//  6. fileName/parentDirectory of the stem; parentDirectory always gets a trailing '\'.
//  7. directories = parentDirectory without the trailing separator, split on '\' — the drive
//     token "C:" is element 0, UNC paths yield leading EMPTY segments (docs/02 § 5.3).
//  8. the 21 fixed literals in exactly steps a→h order, ordinal and CASE-SENSITIVE,
//     strings.ReplaceAll semantics (all occurrences), applied to the progressively rewritten
//     string.
//  9. (dN)/(DN): token number = len(dirs)-1-index, high numbers first (index 0 rewrites (d3)
//     before (d2) … before (d0)); (d{depth-1}) is the drive token, and (dN)/(DN) beyond the
//     depth or negative are LEFT VERBATIM in the output (parentheses survive IsPathValid).
//  10. (n:i) = numberIndex (1-based), (n:c) = numberMax — no zero padding.
//  11. (d:<format>) date family: regex `\(d:(?<format>[^)]*)\)`, rendered from e.Now() and
//     sanitized '/'→'-' ':'→”' on the RENDERED text (the format may contain neither ')').
//  12. the "." + outputExtension append — UNCONDITIONAL, even after (o)/(O) already put it in.
//
// Unknown tokens are never stripped (step 13 of the spec).
func (e *Engine) Render(inputPath string, outputType domain.OutputType, template string, numberIndex, numberMax int) (string, error) {
	if inputPath == "" {
		return "", domain.ErrInvalidInputPathArg
	}

	// Step 2 — Path.GetExtension(inputFilePath).Substring(1).
	fullExt := dotNetGetExtension(inputPath)
	if fullExt == "" {
		// C#: "".Substring(1) throws ArgumentOutOfRangeException (PathHelpers.cs:149). Reproduced
		// as an error; ConversionJob surfaces it as a job-initialization failure.
		return "", fmt.Errorf("invalid input file path %q: missing file extension", inputPath)
	}
	inputExtension := fullExt[1:]

	// Step 3.
	inputPathWithoutExtension := inputPath[:len(inputPath)-len(fullExt)]

	// Step 4.
	outputExtension := outputType.FileExtension()

	// Step 5.
	if template == "" {
		return inputPathWithoutExtension + "." + outputExtension, nil
	}

	// Step 6.
	fileName := e.FileName(inputPathWithoutExtension)
	parentDirectory := dotNetGetDirectoryName(inputPathWithoutExtension)
	if !strings.HasSuffix(parentDirectory, `\`) {
		parentDirectory += `\`
	}

	// Step 7 — parentDirectory minus its trailing separator, split on '\'.
	directories := strings.Split(parentDirectory[:len(parentDirectory)-1], `\`)

	// Step 8 — literal replacements in exact source order (PathHelpers.cs:171-200).
	out := template
	out = strings.ReplaceAll(out, "(path)", parentDirectory)
	out = strings.ReplaceAll(out, "(p)", parentDirectory)

	out = strings.ReplaceAll(out, "(filename)", fileName)
	out = strings.ReplaceAll(out, "(f)", fileName)
	out = strings.ReplaceAll(out, "(F)", strings.ToUpper(fileName))

	outExtUpper := strings.ToUpper(outputExtension)
	out = strings.ReplaceAll(out, "(outputext)", outputExtension)
	out = strings.ReplaceAll(out, "(o)", outputExtension)
	out = strings.ReplaceAll(out, "(O)", outExtUpper)

	inputExtUpper := strings.ToUpper(inputExtension)
	out = strings.ReplaceAll(out, "(inputext)", inputExtension)
	out = strings.ReplaceAll(out, "(i)", inputExtension)
	out = strings.ReplaceAll(out, "(I)", inputExtUpper)

	documents, err := e.specialFolder(FolderDocuments)
	if err != nil {
		return "", err
	}
	out = strings.ReplaceAll(out, "(p:d)", documents)
	out = strings.ReplaceAll(out, "(p:documents)", documents)

	music, err := e.specialFolder(FolderMusic)
	if err != nil {
		return "", err
	}
	out = strings.ReplaceAll(out, "(p:m)", music)
	out = strings.ReplaceAll(out, "(p:music)", music)

	videos, err := e.specialFolder(FolderVideos)
	if err != nil {
		return "", err
	}
	out = strings.ReplaceAll(out, "(p:v)", videos)
	out = strings.ReplaceAll(out, "(p:videos)", videos)

	pictures, err := e.specialFolder(FolderPictures)
	if err != nil {
		return "", err
	}
	out = strings.ReplaceAll(out, "(p:p)", pictures)
	out = strings.ReplaceAll(out, "(p:pictures)", pictures)

	// Step 9 — ancestor tokens, high numbers first (index 0 → token len-1 … token 0).
	for index := 0; index < len(directories); index++ {
		tokenNumber := len(directories) - index - 1
		seg := directories[index]
		out = strings.ReplaceAll(out, fmt.Sprintf("(d%d)", tokenNumber), seg)
		out = strings.ReplaceAll(out, fmt.Sprintf("(D%d)", tokenNumber), strings.ToUpper(seg))
	}

	// Step 10 — counters.
	out = strings.ReplaceAll(out, "(n:i)", strconv.Itoa(numberIndex))
	out = strings.ReplaceAll(out, "(n:c)", strconv.Itoa(numberMax))

	// Step 11 — date tokens.
	now := e.now()
	out = dateRegex.ReplaceAllStringFunc(out, func(match string) string {
		sub := dateRegex.FindStringSubmatch(match)
		format := ""
		if len(sub) > 1 {
			format = sub[1]
		}
		return sanitizeDate(renderCSharpDate(format, now))
	})

	// Step 12 — unconditional extension append.
	out += "." + outputExtension
	return out, nil
}

func (e *Engine) now() time.Time {
	if e.Now != nil {
		return e.Now()
	}
	return time.Now()
}

// specialFolder resolves one of the four known folders and appends the trailing backslash the
// legacy code added via `+ "\\"` (PathHelpers.cs:186-200).
func (e *Engine) specialFolder(f Folder) (string, error) {
	fn := e.KnownFolder
	if fn == nil {
		fn = resolveKnownFolder
	}
	path, err := fn(f)
	if err != nil {
		return "", fmt.Errorf("can't resolve known folder %v: %w", f, err)
	}
	return path + `\`, nil
}

// dotNetGetDirectoryName reproduces System.IO.Path.GetDirectoryName for the backslash world:
// everything up to (and including) the last separator, with the root special cases
// ("C:\x" → "C:\", "\srv" → "\"). A name with no separator returns "".
func dotNetGetDirectoryName(path string) string {
	i := strings.LastIndexByte(path, '\\')
	if i < 0 {
		return ""
	}
	if i == 0 {
		return `\`
	}
	// Drive roots like "C:\" already keep the trailing separator (.NET behavior).
	if i == 2 && path[1] == ':' {
		return path[:i+1]
	}
	// UNC server component root "\\srv\".
	if i > 1 && path[0] == '\\' && path[1] == '\\' && strings.Count(path[:i], `\`) == 2 {
		return path[:i+1]
	}
	return path[:i]
}

// sanitizeDate is the PathHelpers.cs:211 post-processing: '/'→'-' and ':'→”' (apostrophe) on
// the RENDERED date, making Windows-illegal characters safe.
func sanitizeDate(s string) string {
	s = strings.ReplaceAll(s, "/", "-")
	return strings.ReplaceAll(s, ":", "'")
}

// renderCSharpDate implements the .NET custom-format subset the template engine needs, walking
// the format token by token instead of mapping onto a Go layout (Go layouts are ambiguous for
// literal digits). Translation table (BUILDLOG_A):
//
//	yyyy→4-digit year  yy→2-digit  y→like yy
//	MMMM→January  MMM→Jan  MM→01  M→1
//	dddd→Monday  ddd→Mon  dd→02  d→2
//	HH→15 (zero-padded 24h)  H→15 (C# omits the pad; Go port pads — documented)
//	hh→03  h→3  (12-hour)
//	MM/mm disambiguation is case-sensitive exactly like .NET (mm minutes, MM months)
//	ss→05  s→5   f/ff/fff→.0/.00/.000   tt→PM  t→P
//	'…'/''…'' quoted literals pass through; any other character is a literal,
//	including ':' and '/' which the sanitizer then rewrites.
//
// The EMPTY format is the .NET DateTime.ToString("") general pattern
// "M/d/yyyy h:mm:ss tt" (docs/02 § 5.1 step 11 note).
func renderCSharpDate(format string, t time.Time) string {
	if format == "" {
		format = "M/d/yyyy h:mm:ss tt"
	}
	var b strings.Builder
	for i := 0; i < len(format); {
		c := format[i]
		switch c {
		case 'y':
			run := countRun(format, i, 'y')
			if run == 1 || run == 2 {
				b.WriteString(fmt.Sprintf("%02d", t.Year()%100))
			} else {
				b.WriteString(fmt.Sprintf("%04d", t.Year()))
			}
			i += run
		case 'M':
			run := countRun(format, i, 'M')
			switch {
			case run >= 4:
				b.WriteString(t.Format("January"))
			case run == 3:
				b.WriteString(t.Format("Jan"))
			case run == 2:
				b.WriteString(fmt.Sprintf("%02d", int(t.Month())))
			default:
				b.WriteString(strconv.Itoa(int(t.Month())))
			}
			i += run
		case 'd':
			run := countRun(format, i, 'd')
			switch {
			case run >= 4:
				b.WriteString(t.Format("Monday"))
			case run == 3:
				b.WriteString(t.Format("Mon"))
			case run == 2:
				b.WriteString(fmt.Sprintf("%02d", t.Day()))
			default:
				b.WriteString(strconv.Itoa(t.Day()))
			}
			i += run
		case 'H':
			run := countRun(format, i, 'H')
			_ = run
			b.WriteString(fmt.Sprintf("%02d", t.Hour()))
			i += run
		case 'h':
			run := countRun(format, i, 'h')
			h := t.Hour() % 12
			if h == 0 {
				h = 12
			}
			if run >= 2 {
				b.WriteString(fmt.Sprintf("%02d", h))
			} else {
				b.WriteString(strconv.Itoa(h))
			}
			i += run
		case 'm':
			run := countRun(format, i, 'm')
			if run >= 2 {
				b.WriteString(fmt.Sprintf("%02d", t.Minute()))
			} else {
				b.WriteString(strconv.Itoa(t.Minute()))
			}
			i += run
		case 's':
			run := countRun(format, i, 's')
			if run >= 2 {
				b.WriteString(fmt.Sprintf("%02d", t.Second()))
			} else {
				b.WriteString(strconv.Itoa(t.Second()))
			}
			i += run
		case 'f':
			run := countRun(format, i, 'f')
			digits := t.Nanosecond() / pow10(9-run)
			b.WriteString(".")
			b.WriteString(fmt.Sprintf("%0*d", run, digits))
			i += run
		case 't':
			run := countRun(format, i, 't')
			if run >= 2 {
				b.WriteString(t.Format("PM"))
			} else {
				b.WriteString(t.Format("PM")[:1])
			}
			i += run
		case '\'', '"':
			quote := c
			i++
			for i < len(format) {
				if format[i] == quote {
					if i+1 < len(format) && format[i+1] == quote {
						b.WriteByte(quote) // doubled quote = literal quote
						i += 2
						continue
					}
					i++
					break
				}
				b.WriteByte(format[i])
				i++
			}
		default:
			b.WriteByte(c)
			i++
		}
	}
	return b.String()
}

func countRun(s string, from int, c byte) int {
	n := 0
	for from+n < len(s) && s[from+n] == c {
		n++
	}
	return n
}

func pow10(n int) int {
	p := 1
	for i := 0; i < n; i++ {
		p *= 10
	}
	return p
}
