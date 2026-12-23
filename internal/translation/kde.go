package translation

import (
	"bufio"
	"context"
	"encoding/json"
	"encoding/xml"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
)

type kdeLayout struct {
	name         string
	variant      string
	variantKnown bool
}

type kdeLayoutNames struct {
	shortName, longName string
	legacy              bool
}

type xkbConfigItem struct {
	Name        string   `xml:"name"`
	Description string   `xml:"description"`
	Languages   []string `xml:"languageList>iso639Id"`
}

type xkbLayout struct {
	Config   xkbConfigItem   `xml:"configItem"`
	Variants []xkbConfigItem `xml:"variantList>variant>configItem"`
}

// KDELanguages returns the languages of KDE Plasma's configured keyboard
// layouts, in desktop order, using the session bus and the XKB registry.
func KDELanguages(ctx context.Context) ([]string, error) {
	if runtime.GOOS != "linux" {
		return nil, ErrLayoutsUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, "busctl", "--user", "--json=short", "call",
		"org.kde.keyboard", "/Layouts", "org.kde.KeyboardLayouts", "getLayoutsList").Output()
	if err != nil {
		return nil, ErrLayoutsUnavailable
	}
	inputs, err := decodeKDELayouts(output)
	if err != nil {
		return nil, err
	}
	root := os.Getenv("XKB_CONFIG_ROOT")
	if root == "" {
		root = "/usr/share/X11/xkb"
	}
	file, err := os.Open(filepath.Join(root, "rules", "evdev.xml"))
	if err != nil {
		return nil, ErrLayoutsUnavailable
	}
	defer file.Close()
	var registry struct {
		Layouts []xkbLayout `xml:"layoutList>layout"`
	}
	if err := xml.NewDecoder(file).Decode(&registry); err != nil || len(registry.Layouts) == 0 {
		return nil, ErrLayoutsUnavailable
	}

	configured := make([]kdeLayout, 0, len(inputs))
	for _, input := range inputs {
		configured = append(configured, resolveKDELayout(input, registry.Layouts))
	}
	configured = applyKDEConfiguration(configured)

	var languages []string
	for _, input := range configured {
		for _, layout := range registry.Layouts {
			if layout.Config.Name != input.name {
				continue
			}
			for _, code := range layout.languages(input.variant) {
				if code := languageCode(code); code != "" {
					languages = append(languages, code)
				}
			}
			break
		}
	}
	return languages, nil
}

func resolveKDELayout(input kdeLayoutNames, registry []xkbLayout) kdeLayout {
	if input.legacy {
		return resolveLegacyKDELayout(input.longName, registry)
	}
	result := kdeLayout{name: input.shortName}
	if input.longName == "" {
		return result
	}
	for _, layout := range registry {
		if layout.Config.Name != input.shortName {
			continue
		}
		if input.longName == layout.Config.Description {
			result.variantKnown = true
			return result
		}
		for _, variant := range layout.Variants {
			if input.longName == variant.Description {
				result.variant, result.variantKnown = variant.Name, true
				break
			}
		}
		break
	}
	return result
}

// Older Plasma replies can use XKB descriptions in place of layout IDs.
func resolveLegacyKDELayout(input string, registry []xkbLayout) kdeLayout {
	if input == "" {
		return kdeLayout{}
	}
	encodedName, encodedVariant, hasVariant := strings.Cut(input, "(")
	for _, layout := range registry {
		name := layout.Config.Name
		if input == name || input == layout.Config.Description {
			return kdeLayout{name: name}
		}
		if hasVariant && encodedName == name {
			variant := strings.TrimSuffix(encodedVariant, ")")
			return kdeLayout{name: name, variant: variant, variantKnown: variant != ""}
		}
		for _, variant := range layout.Variants {
			if input == variant.Description {
				return kdeLayout{name: name, variant: variant.Name, variantKnown: true}
			}
		}
	}
	return kdeLayout{name: input}
}

func (layout xkbLayout) languages(variant string) []string {
	for _, choice := range layout.Variants {
		if choice.Name == variant && len(choice.Languages) != 0 {
			return choice.Languages
		}
	}
	return layout.Config.Languages
}

func decodeKDELayouts(data []byte) ([]kdeLayoutNames, error) {
	var reply struct {
		Type string            `json:"type"`
		Data []json.RawMessage `json:"data"`
	}
	if json.Unmarshal(data, &reply) != nil || len(reply.Data) != 1 {
		return nil, ErrLayoutsUnavailable
	}
	var layouts []kdeLayoutNames
	switch reply.Type {
	case "a(sss)":
		var rows [][]string
		if json.Unmarshal(reply.Data[0], &rows) != nil {
			return nil, ErrLayoutsUnavailable
		}
		for _, row := range rows {
			if len(row) != 3 {
				return nil, ErrLayoutsUnavailable
			}
			layouts = append(layouts, kdeLayoutNames{shortName: row[0], longName: row[2]})
		}
	case "as": // Older Plasma versions return layout names as strings.
		var names []string
		if json.Unmarshal(reply.Data[0], &names) != nil {
			return nil, ErrLayoutsUnavailable
		}
		for _, name := range names {
			layouts = append(layouts, kdeLayoutNames{longName: name, legacy: true})
		}
	default:
		return nil, ErrLayoutsUnavailable
	}
	return layouts, nil
}

// Plasma's D-Bus reply may omit recognizable variant descriptions or move a
// spare layout. Use the saved configuration when the layout entries match.
func applyKDEConfiguration(layouts []kdeLayout) []kdeLayout {
	dir, err := os.UserConfigDir()
	if err != nil {
		return layouts
	}
	file, err := os.Open(filepath.Join(dir, "kxkbrc"))
	if err != nil {
		return layouts
	}
	defer file.Close()

	var names, variants []string
	inLayout := false
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "[") {
			inLayout = line == "[Layout]"
			continue
		}
		if !inLayout {
			continue
		}
		key, value, _ := strings.Cut(line, "=")
		switch key {
		case "LayoutList":
			names = strings.Split(value, ",")
		case "VariantList":
			variants = strings.Split(value, ",")
		}
	}
	if scanner.Err() != nil || len(names) != len(layouts) {
		return layouts
	}

	return orderKDELayouts(layouts, names, variants)
}

func orderKDELayouts(layouts []kdeLayout, names, variants []string) []kdeLayout {
	remaining := slices.Clone(layouts)
	ordered := make([]kdeLayout, 0, len(layouts))
	for i, name := range names {
		saved := kdeLayout{name: name}
		if i < len(variants) {
			saved.variant = variants[i]
		}
		index := slices.IndexFunc(remaining, func(layout kdeLayout) bool {
			return layout.name == name && layout.variantKnown && layout.variant == saved.variant
		})
		if index < 0 {
			index = slices.IndexFunc(remaining, func(layout kdeLayout) bool {
				return layout.name == name && !layout.variantKnown
			})
		}
		if index < 0 {
			index = slices.IndexFunc(remaining, func(layout kdeLayout) bool { return layout.name == name })
		}
		if index < 0 {
			return layouts
		}
		input := remaining[index]
		if !input.variantKnown {
			input.variant = saved.variant
		}
		ordered = append(ordered, input)
		remaining = slices.Delete(remaining, index, index+1)
	}
	return ordered
}
