//go:build linux

package translation_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"ader/internal/translation"
)

func TestKDELanguages(t *testing.T) {
	root := t.TempDir()
	t.Setenv("PATH", root)
	t.Setenv("XKB_CONFIG_ROOT", root)
	t.Setenv("XDG_CONFIG_HOME", root)
	writeFixtureFile(t, root, "busctl", `#!/bin/sh
[ "$*" = '--user --json=short call org.kde.keyboard /Layouts org.kde.KeyboardLayouts getLayoutsList' ] || exit 1
printf '%s\n' '{"type":"a(sss)","data":[[["ru","","Russian"],["ch","Custom label","French (Switzerland)"],["us","","English (US)"],["custom","","Custom"]]]}'
`, 0o700)
	writeFixtureFile(t, root, "kxkbrc", "[Layout]\nLayoutList=ru,ch,us,custom\nVariantList=,fr,,\n", 0o600)
	if err := os.Mkdir(filepath.Join(root, "rules"), 0o700); err != nil {
		t.Fatal(err)
	}
	writeFixtureFile(t, root, "rules/evdev.xml", `<?xml version="1.0"?>
<xkbConfigRegistry><layoutList>
<layout><configItem><name>us</name><languageList><iso639Id>eng</iso639Id></languageList></configItem></layout>
<layout><configItem><name>ru</name><languageList><iso639Id>rus</iso639Id></languageList></configItem></layout>
<layout><configItem><name>ch</name><languageList><iso639Id>deu</iso639Id></languageList></configItem>
  <variantList><variant><configItem><name>fr</name><languageList><iso639Id>fra</iso639Id></languageList></configItem></variant></variantList>
</layout>
</layoutList></xkbConfigRegistry>`, 0o600)
	got, err := translation.KDELanguages(context.Background())
	want := []string{"ru", "fr", "en"}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("KDELanguages = %v, %v, want %v", got, err, want)
	}
}

func TestKDESessionUnavailable(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	_, err := translation.KDELanguages(context.Background())
	if !errors.Is(err, translation.ErrLayoutsUnavailable) {
		t.Fatalf("KDELanguages error = %v, want %v", err, translation.ErrLayoutsUnavailable)
	}
}

func writeFixtureFile(t *testing.T, root, name, data string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(root, name), []byte(data), mode); err != nil {
		t.Fatal(err)
	}
}

func TestKDELayoutNamesAndConfiguredOrder(t *testing.T) {
	tests := []struct {
		name, reply, config string
		want                []string
	}{
		{
			name:  "legacy display names",
			reply: `{"type":"as","data":[["English (US)","Russian","French (Switzerland)"]]}`,
			want:  []string{"en", "ru", "fr"},
		},
		{
			name:  "modern long name identifies a variant without saved config",
			reply: `{"type":"a(sss)","data":[[["ch","Swiss","French (Switzerland)"],["us","","English (US)"]]]}`,
			want:  []string{"fr", "en"},
		},
		{
			name:   "saved order cannot replace an explicit live variant",
			reply:  `{"type":"a(sss)","data":[[["us","","English (US)"],["ch","","French (Switzerland)"]]]}`,
			config: "[Layout]\nLayoutList=ch,us\nVariantList=it,\n",
			want:   []string{"fr", "en"},
		},
		{
			name:   "saved variant cannot replace an explicit live base layout",
			reply:  `{"type":"a(sss)","data":[[["ch","","German (Switzerland)"],["us","","English (US)"]]]}`,
			config: "[Layout]\nLayoutList=ch,us\nVariantList=fr,\n",
			want:   []string{"de", "en"},
		},
		{
			name:  "a long name cannot match another layout's variant",
			reply: `{"type":"a(sss)","data":[[["ru","","French (Switzerland)"],["us","","English (US)"]]]}`,
			want:  []string{"ru", "en"},
		},
		{
			name:   "saved variant fills an unrecognized long name",
			reply:  `{"type":"a(sss)","data":[[["ch","Swiss","Clavier suisse"],["us","","English (US)"]]]}`,
			config: "[Layout]\nLayoutList=ch,us\nVariantList=fr,\n",
			want:   []string{"fr", "en"},
		},
		{
			name:   "active spare changes the bus order",
			reply:  `{"type":"a(sss)","data":[[["us","","English (US)"],["de","","German"],["ru","","Russian"]]]}`,
			config: "[Layout]\nLayoutList=us,ru,de\nVariantList=,,\n",
			want:   []string{"en", "ru", "de"},
		},
		{
			name:   "saved variants stay aligned with repeated layout names",
			reply:  `{"type":"a(sss)","data":[[["ch","French","French (Switzerland)"],["ch","German","German (Switzerland)"],["us","","English (US)"],["ru","","Russian"]]]}`,
			config: "[Layout]\nLayoutList=ch,us,ch,ru\nVariantList=fr,,,\n",
			want:   []string{"fr", "en", "de", "ru"},
		},
		{
			name:   "saved list describes different layouts",
			reply:  `{"type":"a(sss)","data":[[["us","","English (US)"],["de","","German"],["ru","","Russian"]]]}`,
			config: "[Layout]\nLayoutList=us,ru,ch\nVariantList=,,fr\n",
			want:   []string{"en", "de", "ru"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			t.Setenv("PATH", root)
			t.Setenv("XKB_CONFIG_ROOT", root)
			t.Setenv("XDG_CONFIG_HOME", root)
			t.Setenv("ADER_KDE_LAYOUT_FIXTURE", tc.reply)
			writeFixtureFile(t, root, "busctl", "#!/bin/sh\nprintf '%s\\n' \"$ADER_KDE_LAYOUT_FIXTURE\"\n", 0o700)
			if tc.config != "" {
				writeFixtureFile(t, root, "kxkbrc", tc.config, 0o600)
			}
			if err := os.Mkdir(filepath.Join(root, "rules"), 0o700); err != nil {
				t.Fatal(err)
			}
			writeFixtureFile(t, root, "rules/evdev.xml", `<?xml version="1.0"?>
<xkbConfigRegistry><layoutList>
<layout><configItem><name>us</name><description>English (US)</description><languageList><iso639Id>eng</iso639Id></languageList></configItem></layout>
<layout><configItem><name>ru</name><description>Russian</description><languageList><iso639Id>rus</iso639Id></languageList></configItem></layout>
<layout><configItem><name>de</name><description>German</description><languageList><iso639Id>deu</iso639Id></languageList></configItem></layout>
<layout><configItem><name>ch</name><description>German (Switzerland)</description><languageList><iso639Id>deu</iso639Id></languageList></configItem>
  <variantList>
    <variant><configItem><name>fr</name><description>French (Switzerland)</description><languageList><iso639Id>fra</iso639Id></languageList></configItem></variant>
    <variant><configItem><name>it</name><description>Italian (Switzerland)</description><languageList><iso639Id>ita</iso639Id></languageList></configItem></variant>
  </variantList>
</layout>
</layoutList></xkbConfigRegistry>`, 0o600)
			got, err := translation.KDELanguages(context.Background())
			if err != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("KDELanguages = %v, %v, want %v", got, err, tc.want)
			}
		})
	}
}
