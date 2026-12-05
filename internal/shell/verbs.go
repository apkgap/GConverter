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
//     00_ConfigurePresets leaf, which carries --settings.
//  2. Every child item under a cascading parent MUST live under .\shell\<OrderedKey>.
//  3. Windows 11's NEW context menu only DISPLAYS the first 16 items of a static SubCommands
//     cascade — it is a display clip, NOT a registration budget. The classic "show more options"
//     cascade has no item limit, and the original File Converter always registered the FULL
//     preset tree (161 subkeys; QA_REPORT G6/R6). The former buildBalancedCompactTree treated
//     the 16 as a hard cap and DELETED presets (live regression 2026-11-29: a 76-preset catalog
//     shipped only 12 presets + Configure — Scale/Rotate/Tempo-Pitch/DVD-CDA/Ogg/Aac/Avi…
//     unreachable from the right-click menu entirely). That deletion is RETIRED:
//     BuildVerbTree now registers every preset again and NUMBERS each level so the most-used
//     entries come first — Images at 01 (Webp/Png/Jpg/Gif/Avif at 01–05 inside it), then Video,
//     Audio, the single To Pdf leaf, then the Extract/Other category groups and the catalog
//     folder groups alphabetically. Configure presets stays first at 00 so clipped menus
//     still expose Settings.
package shell

import (
	"fmt"
	"sort"
	"strings"

	"github.com/apkgap/gconverter/internal/domain"
)

const MenuKeyName = "GConverter"
const LegacyMenuKeyName = "FileConverter"
const MenuTitle = "GConverter"
const ConfigureItemLabel = "Configure presets..."
const ConfigureItemKey = "00_ConfigurePresets"
const compressPDFItemKey = "00a_CompressPdf"

var RootClasses = []string{"*", "Directory", "Drive"}

// classShowsWithoutShift reports whether a class shows the menu without the Shift key. Only the
// file class ("*") is registered unmodified; Directory/Drive carry the Extended keyword so the
// cascade does not flood every folder/drive right-click (port deviation note, docs/03).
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
	ECF_SEPARATORAFTER          = 0x40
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
	sepAfter   bool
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

// categoryPriority ranks root-level presets inside their category group, most-used first — the
// leading items are exactly what Win11's new menu keeps when it clips a level at 16 (package doc
// rule 3). Categories without a list (Extract, Other) keep catalog order.
var categoryPriority = map[string][]string{
	"Images":    {"to webp", "to png", "to jpg", "to gif", "to avif", "to ico"},
	"Video":     {"to mp4", "to mkv", "to webm", "to avi", "to ogv"},
	"Audio":     {"to mp3", "to flac", "to wav", "to ogg", "to aac"},
	"Documents": {"to pdf"},
}

// leadCategories head the root cascade in this fixed order (usage). Every other root entry —
// Extract/Other category groups and the catalog folder groups — follows alphabetically; the
// Configure presets uses a fixed sort key independently of preset numbering.
var leadCategories = []string{"Images", "Video", "Audio", "Documents"}

func isLeadCategory(cat string) bool {
	for _, c := range leadCategories {
		if c == cat {
			return true
		}
	}
	return false
}

// orderedByPriority puts the presets matching categoryPriority[cat] first (in priority order),
// then the remaining ones in catalog order. Input must already be in catalog order.
func orderedByPriority(cat string, avail []parsedPreset) []parsedPreset {
	used := map[string]bool{}
	out := make([]parsedPreset, 0, len(avail))
	for _, want := range categoryPriority[cat] {
		for _, p := range avail {
			if !used[p.fullName] && strings.EqualFold(strings.TrimSpace(p.shortName), want) {
				used[p.fullName] = true
				out = append(out, p)
				break
			}
		}
	}
	for _, p := range avail {
		if !used[p.fullName] {
			used[p.fullName] = true
			out = append(out, p)
		}
	}
	return out
}

func presetLeaf(p parsedPreset) *menuNode {
	return &menuNode{label: p.shortName, keyHint: sanitizeKeySegment(p.shortName), fullName: p.fullName}
}

// categoryNode renders one category's root-level presets as a direct leaf when there is exactly
// one (the classic "04_To Pdf" shape) and as a cascade group otherwise.
func categoryNode(cat string, items []parsedPreset) *menuNode {
	if len(items) == 1 {
		return presetLeaf(items[0])
	}
	g := &menuNode{label: cat, keyHint: sanitizeKeySegment(cat)}
	for _, p := range items {
		g.children = append(g.children, presetLeaf(p))
	}
	return g
}

// lessLabel sorts group labels alphabetically (case-insensitive; raw compare breaks case ties so
// the ordering is strict and deterministic).
func lessLabel(a, b string) bool {
	la, lb := strings.ToLower(a), strings.ToLower(b)
	if la != lb {
		return la < lb
	}
	return a < b
}

// buildFullMenuTree composes the COMPLETE preset cascade: every catalog preset appears in the
// menu, nothing is ever deleted (package doc rule 3 — full tree + usage-first numbering, not a
// registration cap). Root-level presets are grouped by category with the most-used formats
// numbered first; folder presets keep their verbatim catalog cascades (catalog order inside);
// lead categories (Images/Video/Audio/Documents) occupy the first root slots, everything else
// sorts alphabetically after them. The settings leaf uses its own first-position key.
func buildFullMenuTree(parsed []parsedPreset) *menuNode {
	root := &menuNode{label: MenuTitle}

	byCat := map[string][]parsedPreset{}
	var catSeen []string
	folders := map[string]*menuNode{}
	var folderSeen []string
	for _, p := range parsed {
		if len(p.folders) == 0 {
			cat := categorizePreset(p.shortName)
			if _, ok := byCat[cat]; !ok {
				catSeen = append(catSeen, cat)
			}
			byCat[cat] = append(byCat[cat], p)
			continue
		}
		top := p.folders[0]
		node, ok := folders[top]
		if !ok {
			node = &menuNode{label: top, keyHint: sanitizeKeySegment(top)}
			folders[top] = node
			folderSeen = append(folderSeen, top)
		}
		cur := node
		for _, f := range p.folders[1:] {
			if f == "" {
				continue
			}
			cur = findOrAddFolder(cur, f)
		}
		cur.children = append(cur.children, presetLeaf(p))
	}

	for _, cat := range leadCategories {
		if len(byCat[cat]) > 0 {
			root.children = append(root.children,
				categoryNode(cat, orderedByPriority(cat, byCat[cat])))
		}
	}

	var rest []*menuNode
	for _, cat := range catSeen {
		if !isLeadCategory(cat) {
			rest = append(rest, categoryNode(cat, orderedByPriority(cat, byCat[cat])))
		}
	}
	for _, name := range folderSeen {
		rest = append(rest, folders[name])
	}
	sort.SliceStable(rest, func(i, j int) bool { return lessLabel(rest[i].label, rest[j].label) })
	root.children = append(root.children, rest...)

	root.children = append(root.children, &menuNode{
		label:      ConfigureItemLabel,
		keyHint:    "ConfigurePresets",
		isSettings: true,
		sepAfter:   len(parsed) > 0,
	})
	return root
}

// BuildVerbTree creates the static Explorer cascade for the requested class: the FULL preset
// tree (every catalog preset, numbered usage-first per level — package doc rule 3). MUIVerb
// labels the root, which stays a pure cascade parent — it owns NO \command (that would
// kill submenu expansion, see the package doc); Settings opens via the 00_ConfigurePresets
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

	// Full tree, every preset — there is deliberately NO 16-item cap here anymore. The old
	// buildBalancedCompactTree deleted presets to fit a supposed shell32 cumulative limit; the
	// limit only clips the Win11 NEW menu's display, while the classic cascade shows everything,
	// so clipping the REGISTRATION made presets unreachable even where Windows could have shown
	// them (live regression 2026-11-29: 76-preset catalog → 12 presets + Configure registered).
	// Numbering (NN_ keys) puts the most-used items first, which is the subset the new menu
	// keeps when it clips — see package doc rule 3.
	rootNode := buildFullMenuTree(parsed)

	verbTarget := launcherPath
	if verbTarget == "" {
		verbTarget = exePath
	}

	// NO root \command entry (deliberately): the root must stay a pure cascade parent or
	// classic menus refuse to expand the submenu on hover (reverted hotfix, package doc §1).
	// Settings is the 00_ConfigurePresets leaf emitted below.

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
			if ch.sepAfter {
				out = append(out, VerbEntry{
					Key:     itemKey,
					Name:    CommandFlagsValueName,
					IsDWORD: true,
					DWORD:   ECF_SEPARATORAFTER,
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

	if class == "*" && verbTarget != "" {
		itemKey := relKey(rootKey, "shell", compressPDFItemKey)
		out = append(out,
			VerbEntry{Key: itemKey, Name: MUIVerbValueName, Value: "Compress PDF"},
			VerbEntry{Key: itemKey, Name: "AppliesTo", Value: `System.FileExtension:=".pdf"`},
			VerbEntry{Key: itemKey, Name: MultiSelectModelValueName, Value: MultiSelectModelPlayer},
			VerbEntry{Key: commandRel(itemKey), Name: DefaultRegValue, Value: VerbCommandLine(verbTarget, domain.PDFCompressionPresetID)},
		)
		if displayIcons && exePath != "" {
			out = append(out, VerbEntry{Key: itemKey, Name: IconValueName, Value: exePath + ",0"})
		}
	}
	emitChildren(rootKey, rootNode.children)
	return out
}

func VerbCommandLine(launcherPath, presetFullName string) string {
	return QuoteExe(launcherPath) + ` --conversion-preset ` + QuoteExe(presetFullName) + ` "%1"`
}

func QuoteExe(s string) string { return `"` + s + `"` }
