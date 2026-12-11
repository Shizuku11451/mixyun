package paths

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolvePortableAndLocale(t *testing.T) {
	base := t.TempDir()
	dirs, err := ResolveWith("linux", base, "")
	if err != nil {
		t.Fatal(err)
	}
	if dirs.Data != filepath.Join(base, "data") || dirs.Cache != filepath.Join(base, "cache") || dirs.Downloads != filepath.Join(base, "downloads") {
		t.Fatalf("unexpected portable dirs: %+v", dirs)
	}
	if err := dirs.Ensure(); err != nil {
		t.Fatal(err)
	}

	t.Setenv("MYGO_LOCALE", "")
	if err := os.WriteFile(filepath.Join(dirs.Data, "locale"), []byte("zh-Hans\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := Locale(dirs.Data); got != "zh-Hans" {
		t.Fatalf("Locale() = %q, want zh-Hans", got)
	}
	if got := NormalizeLocale("zh_CN.UTF-8"); got != "zh-Hans" {
		t.Fatalf("NormalizeLocale(zh_CN.UTF-8) = %q, want zh-Hans", got)
	}
	if got := NormalizeLocale("en_US.UTF-8"); got != "en" {
		t.Fatalf("NormalizeLocale(en_US.UTF-8) = %q, want en", got)
	}
}
