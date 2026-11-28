// Package shell implements the registry-only Windows context-menu integration for the Go port.
//
// Windows Shell Cascading Menu Contract (Microsoft Shell SubCommands spec):
//  1. Every cascading parent uses MUIVerb and an empty SubCommands value. Leave its
//     default value unset: Explorer can show the cascade arrow but skip the child
//     menu when a default label is also present. The ROOT is a pure cascade parent:
//     it must NOT own a \command subkey either — a classic context-menu verb that has
//     BOTH its own command AND submenu children does not expand its submenu on hover
//     (production regression 2026-11-29: the root-settings-command "hotfix" made the
//     flyout show nothing and was REVERSED). Settings is reachable through the
//     99_ConfigurePresets leaf, which carries --settings.
//  2. Every child item under a cascading parent MUST live under .\shell\<OrderedKey>.
//  3. Windows shell32.dll enforces a HARD CUMULATIVE LIMIT of 16 total sub-items (submenu
//     headers + leaf commands combined) beneath any single static SubCommands="" root!
//     Items #17+ are silently dropped by File Explorer. BuildVerbTree therefore enforces a
//     strict <= 16 cumulative node budget: when a catalog has <= 16 total nodes, every preset
//     renders verbatim; when it exceeds 16, presets are balanced across Images, Video, Audio,
//     Documents (To Pdf), and Configure presets... so every media type is always visible.
package shell

import (
	"fmt"
	"strings"
)

const MenuKeyName = "GConverter"
const LegacyMenuKeyName = "FileConverter"
const MenuTitle = "GConverter"
const ConfigureItemLabel = "Configure presets..."
const ConfigureItemKey = "99_ConfigurePresets"

// MaxShellSubItems is Windows shell32.dll's hard cumulative static SubCommands cap (16).
const MaxShellSubItems = 16

var RootClasses = []string{"*", "Directory", "Drive"}

func classShowsWithoutShift(class string) bool { return class == "*" }

func relKey(parts ...string) string {
	return strings.Join(parts, "\\")
}

func classRootRel(class string) string {
	return relKey("Classes", class, "shell", MenuKeyName)
}

func legacyClassRootRel(class string) string {
	return relKey("Classes", class, "shell", LegacyMenuKeyName)
}

func commandRel(rel string) string {
	return relKey(rel, "command")
}

func appKeyRel() string       { return "GConverter" }
func legacyAppKeyRel() string { return "FileConverter" }

const (
	PathValueName               = "Path"
	DisplayPresetIconsValueName = "DisplayPresetIcons"
	ExtendedValueName           = "Extended"
	IconValueName               = "Icon"
	PositionValueName           = "Position"
	PositionBottom              = "Bottom"
	MUIVerbValueName            = "MUIVerb"
	SubCommandsValueName        = "SubCommands"
	MultiSelectModelValueName   = "MultiSelectModel"
	MultiSelectModelPlayer      = "Player"
	CommandFlagsValueName       = "CommandFlags"
	ECF_SEPARATORBEFORE         = 0x20
	DefaultRegValue             = ""
)

func parseLegacyBool(raw string, present bool) bool {
	if !present {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(raw), "true")
}

// VerbEntry represents one registry value to write under Key (store-relative).
// When IsDWORD is true, DWORD is written as REG_DWORD; otherwise Value is written as REG_SZ.
type VerbEntry struct {
	Key     string
	Name    string
	Value   string
	IsDWORD bool
	DWORD   uint32
}

type menuNode struct {
	label      string
	keyHint    string
	fullName   string // non-empty for preset leaves
	isSettings bool
	sepBefore  bool
	children   []*menuNode
}

type parsedPreset struct {
	fullName  string
	folders   []string
	shortName string
}

func sanitizeKeySegment(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '\\', '/', ':', '*', '?', '"', '<', '>', '|', 0:
			b.WriteByte('_')
		default:
			b.WriteRune(r)
		}
	}
	res := strings.TrimSpace(b.String())
	if res == "" {
		return "Item"
	}
	return res
}

func findOrAddFolder(parent *menuNode, label string) *menuNode {
	for _, ch := range parent.children {
		if len(ch.children) > 0 || (ch.fullName == "" && !ch.isSettings) {
			if ch.label == label {
				return ch
			}
		}
	}
	f := &menuNode{label: label, keyHint: sanitizeKeySegment(label)}
	parent.children = append(parent.children, f)
	return f
}

// countCumulativeNodes counts all descendant nodes (submenu headers + leaves) under root.
func countCumulativeNodes(n *menuNode) int {
	total := 0
	for _, ch := range n.children {
		total++
		total += countCumulativeNodes(ch)
	}
	return total
}

func categorizePreset(shortName string) string {
	low := strings.ToLower(strings.TrimSpace(shortName))
	if strings.HasPrefix(low, "extract ") {
		return "Extract"
	}
	for _, ext := range []string{"webp", "png", "jpg", "jpeg", "avif", "ico", "gif"} {
		if low == "to "+ext || strings.HasPrefix(low, "to "+ext+" ") {
			return "Images"
		}
	}
	for _, ext := range []string{"mp4", "mkv", "webm", "avi", "ogv"} {
		if low == "to "+ext || strings.HasPrefix(low, "to "+ext+" ") {
			return "Video"
		}
	}
	for _, ext := range []string{"mp3", "flac", "wav", "ogg", "aac"} {
		if low == "to "+ext || strings.HasPrefix(low, "to "+ext+" ") {
			return "Audio"
		}
	}
	if low == "to pdf" || strings.HasPrefix(low, "to pdf ") {
		return "Documents"
	}
	return "Other"
}

// buildBalancedCompactTree fits large preset catalogs (> 16 cumulative nodes) into Windows's
// strict 16-item cumulative SubCommands budget while guaranteeing Images, Video, Audio,
// Documents (To Pdf), and Configure presets... are ALL visible in File Explorer.
func buildBalancedCompactTree(parsed []parsedPreset) *menuNode {
	root := &menuNode{label: MenuTitle}

	// Collect flat root presets per category, prioritized by most commonly used formats first.
	priority := map[string][]string{
		"Images":    {"to webp", "to png", "to jpg", "to gif", "to avif", "to ico"},
		"Video":     {"to mp4", "to mkv", "to webm", "to avi", "to ogv"},
		"Audio":     {"to mp3", "to flac", "to wav", "to ogg", "to aac"},
		"Documents": {"to pdf"},
	}
	byCat := map[string][]parsedPreset{}
	for _, p := range parsed {
		if len(p.folders) > 0 {
			continue
		}
		cat := categorizePreset(p.shortName)
		byCat[cat] = append(byCat[cat], p)
	}

	pickOrdered := func(cat string, maxItems int) []parsedPreset {
		avail := byCat[cat]
		if len(avail) == 0 || maxItems <= 0 {
			return nil
		}
		used := map[string]bool{}
		var out []parsedPreset
		for _, want := range priority[cat] {
			if len(out) >= maxItems {
				break
			}
			for _, p := range avail {
				if !used[p.fullName] && strings.EqualFold(strings.TrimSpace(p.shortName), want) {
					used[p.fullName] = true
					out = append(out, p)
					break
				}
			}
		}
		for _, p := range avail {
			if len(out) >= maxItems {
				break
			}
			if !used[p.fullName] {
				used[p.fullName] = true
				out = append(out, p)
			}
		}
		return out
	}

	// Reserve 1 slot for Configure presets... (always present at bottom).
	// Budget remaining = 15 cumulative items across Images, Video, Audio, Documents.
	// Standard full catalog allocation:
	//   Images (1 header + 5 leaves = 6)
	//   Video  (1 header + 3 leaves = 4)
	//   Audio  (1 header + 3 leaves = 4)
	//   To Pdf (1 direct leaf       = 1)
	//   Configure presets...        = 1
	//   Total                       = 16 (exact Windows shell32 limit!)
	budget := MaxShellSubItems - 1 // 15

	docs := pickOrdered("Documents", 1)
	if len(docs) == 1 {
		budget -= 1
	}

	addGroup := func(label string, items []parsedPreset) {
		if len(items) == 0 || budget <= 0 {
			return
		}
		if len(items) == 1 {
			root.children = append(root.children, &menuNode{
				label:    items[0].shortName,
				keyHint:  sanitizeKeySegment(items[0].shortName),
				fullName: items[0].fullName,
			})
			budget--
			return
		}
		if budget < 2 {
			return
		}
		maxLeaves := budget - 1
		if len(items) > maxLeaves {
			items = items[:maxLeaves]
		}
		folder := &menuNode{label: label, keyHint: sanitizeKeySegment(label)}
		for _, p := range items {
			folder.children = append(folder.children, &menuNode{
				label:    p.shortName,
				keyHint:  sanitizeKeySegment(p.shortName),
				fullName: p.fullName,
			})
		}
		root.children = append(root.children, folder)
		budget -= 1 + len(items)
	}

	// Target allocations: Images=5, Video=3, Audio=3 (sum = 6+4+4 = 14 + 1 Pdf + 1 Settings = 16)
	imgs := pickOrdered("Images", 5)
	vids := pickOrdered("Video", 3)
	auds := pickOrdered("Audio", 3)

	addGroup("Images", imgs)
	addGroup("Video", vids)
	addGroup("Audio", auds)

	if len(docs) == 1 {
		root.children = append(root.children, &menuNode{
			label:    docs[0].shortName,
			keyHint:  sanitizeKeySegment(docs[0].shortName),
			fullName: docs[0].fullName,
		})
	}

	// If user had a custom catalog with mostly foldered/other presets and unused budget remains,
	// fill remaining slots up to the 15-item budget.
	if budget > 0 {
		added := map[string]bool{}
		var mark func(*menuNode)
		mark = func(n *menuNode) {
			if n.fullName != "" {
				added[n.fullName] = true
			}
			for _, ch := range n.children {
				mark(ch)
			}
		}
		mark(root)
		for _, p := range parsed {
			if budget <= 0 {
				break
			}
			if added[p.fullName] {
				continue
			}
			added[p.fullName] = true
			root.children = append(root.children, &menuNode{
				label:    p.fullName,
				keyHint:  sanitizeKeySegment(p.fullName),
				fullName: p.fullName,
			})
			budget--
		}
	}

	root.children = append(root.children, &menuNode{
		label:      ConfigureItemLabel,
		keyHint:    "ConfigurePresets",
		isSettings: true,
		sepBefore:  len(root.children) > 0,
	})
	return root
}

// BuildVerbTree creates the static Explorer cascade for the requested class. MUIVerb
// labels the root, which stays a pure cascade parent — it owns NO \command (that would
// kill submenu expansion, see the package doc); Settings opens via the 99_ConfigurePresets
// leaf carrying --settings.
func BuildVerbTree(class, launcherPath, exePath string, presetFullNames []string, displayIcons bool) []VerbEntry {
	var out []VerbEntry
	rootKey := classRootRel(class)

	out = append(out,
		VerbEntry{Key: rootKey, Name: MUIVerbValueName, Value: MenuTitle},
		VerbEntry{Key: rootKey, Name: SubCommandsValueName, Value: ""},
		VerbEntry{Key: rootKey, Name: MultiSelectModelValueName, Value: MultiSelectModelPlayer},
	)
	if exePath != "" {
		out = append(out,
			VerbEntry{Key: rootKey, Name: IconValueName, Value: exePath + ",0"},
			VerbEntry{Key: rootKey, Name: PositionValueName, Value: PositionBottom},
		)
	}
	if !classShowsWithoutShift(class) {
		out = append(out, VerbEntry{Key: rootKey, Name: ExtendedValueName, Value: ""})
	}

	var parsed []parsedPreset
	seen := map[string]bool{}
	for _, fullName := range presetFullNames {
		if fullName == "" || seen[fullName] {
			continue
		}
		seen[fullName] = true
		segments := strings.Split(fullName, "/")
		shortName := segments[len(segments)-1]
		if shortName == "" {
			continue
		}
		parsed = append(parsed, parsedPreset{
			fullName:  fullName,
			folders:   segments[:len(segments)-1],
			shortName: shortName,
		})
	}

	// Build exact verbatim tree first.
	rootNode := &menuNode{label: MenuTitle}
	for _, p := range parsed {
		cur := rootNode
		for _, f := range p.folders {
			if f == "" {
				continue
			}
			cur = findOrAddFolder(cur, f)
		}
		cur.children = append(cur.children, &menuNode{
			label:    p.shortName,
			keyHint:  sanitizeKeySegment(p.shortName),
			fullName: p.fullName,
		})
	}
	rootNode.children = append(rootNode.children, &menuNode{
		label:      ConfigureItemLabel,
		keyHint:    "ConfigurePresets",
		isSettings: true,
		sepBefore:  len(parsed) > 0,
	})

	// If cumulative node count exceeds Windows shell32's 16-item ceiling, switch to the balanced
	// multi-category tree (Images + Video + Audio + Documents + Configure presets <= 16 total).
	if countCumulativeNodes(rootNode) > MaxShellSubItems {
		rootNode = buildBalancedCompactTree(parsed)
	}

	verbTarget := launcherPath
	if verbTarget == "" {
		verbTarget = exePath
	}

	// NO root \command entry (deliberately): the root must stay a pure cascade parent or
	// classic menus refuse to expand the submenu on hover (reverted hotfix, package doc §1).
	// Settings is the 99_ConfigurePresets leaf emitted below.

	var emitChildren func(parentKey string, children []*menuNode)
	emitChildren = func(parentKey string, children []*menuNode) {
		for idx, ch := range children {
			var subKeyName string
			if ch.isSettings {
				subKeyName = ConfigureItemKey
			} else {
				subKeyName = fmt.Sprintf("%02d_%s", idx+1, ch.keyHint)
			}
			itemKey := relKey(parentKey, "shell", subKeyName)

			if len(ch.children) > 0 {
				// Cascading folder node: MUIVerb + SubCommands="", NEVER DefaultRegValue!
				out = append(out,
					VerbEntry{Key: itemKey, Name: MUIVerbValueName, Value: ch.label},
					VerbEntry{Key: itemKey, Name: SubCommandsValueName, Value: ""},
				)
				if displayIcons && exePath != "" {
					out = append(out, VerbEntry{Key: itemKey, Name: IconValueName, Value: exePath + ",0"})
				}
				emitChildren(itemKey, ch.children)
				continue
			}

			// Leaf command verb
			out = append(out, VerbEntry{Key: itemKey, Name: MUIVerbValueName, Value: ch.label})
			if ch.sepBefore {
				out = append(out, VerbEntry{
					Key:     itemKey,
					Name:    CommandFlagsValueName,
					IsDWORD: true,
					DWORD:   ECF_SEPARATORBEFORE,
				})
			}
			if ch.isSettings {
				if displayIcons && exePath != "" {
					out = append(out, VerbEntry{Key: itemKey, Name: IconValueName, Value: exePath + ",0"})
				}
				if exePath != "" {
					out = append(out, VerbEntry{
						Key:   commandRel(itemKey),
						Name:  DefaultRegValue,
						Value: QuoteExe(exePath) + " --settings",
					})
				}
			} else {
				out = append(out, VerbEntry{
					Key:   itemKey,
					Name:  MultiSelectModelValueName,
					Value: MultiSelectModelPlayer,
				})
				if displayIcons && exePath != "" {
					out = append(out, VerbEntry{Key: itemKey, Name: IconValueName, Value: exePath + ",0"})
				}
				if verbTarget != "" {
					out = append(out, VerbEntry{
						Key:   commandRel(itemKey),
						Name:  DefaultRegValue,
						Value: VerbCommandLine(verbTarget, ch.fullName),
					})
				}
			}
		}
	}

	emitChildren(rootKey, rootNode.children)
	return out
}

func VerbCommandLine(launcherPath, presetFullName string) string {
	return QuoteExe(launcherPath) + ` --conversion-preset ` + QuoteExe(presetFullName) + ` "%1"`
}

func QuoteExe(s string) string { return `"` + s + `"` }
