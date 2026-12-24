package ghcli

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseRepo(t *testing.T) {
	for in, want := range map[string]string{
		"acme/tienda":                                     "github.com/acme/tienda",
		"ghe.acme.test/equipo/tienda":                     "ghe.acme.test/equipo/tienda",
		"git@github.com:acme/tienda.git":                  "github.com/acme/tienda",
		"https://github.com/acme/tienda.git":              "github.com/acme/tienda",
		"https://ana:ghp_x@github.com/acme/tienda/":       "github.com/acme/tienda",
		"ssh://git@ssh.github.com:443/acme/tienda.git":    "github.com/acme/tienda",
		"ssh://git@ghe.acme.test:2222/equipo/tienda.nota": "ghe.acme.test/equipo/tienda.nota",
	} {
		if r, err := ParseRepo(in); err != nil || r.String() != want {
			t.Errorf("%q: %v %v, esperaba %s", in, r, err, want)
		}
	}
	for _, in := range []string{"", "tienda", "a/b/c/d", "file:///srv/tienda.git", "/srv/a/tienda", "../a/b", "-x/tienda", "acme/..",
		"https://github.com/acme", "https://ana:secreto@github.com/a/b/c", "acme/tienda?x=1"} {
		r, err := ParseRepo(in)
		if err == nil {
			t.Errorf("%q no es un repo: %v", in, r)
		} else if strings.Contains(err.Error(), "secreto") {
			t.Errorf("el error repite la URL: %v", err)
		}
	}
}

func tarGz(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	tw := tar.NewWriter(gz)
	for n, s := range files {
		if err := tw.WriteHeader(&tar.Header{Name: n, Mode: 0o755, Size: int64(len(s)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		tw.Write([]byte(s))
	}
	tw.Close()
	gz.Close()
	return b.Bytes()
}

func zipped(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	for n, s := range files {
		w, err := zw.Create(n)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(s))
	}
	zw.Close()
	return b.Bytes()
}

func TestInstall(t *testing.T) {
	oldURL, oldAssets, oldPlat, oldLook := BaseURL, Assets, Platform, LookPath
	t.Cleanup(func() { BaseURL, Assets, Platform, LookPath = oldURL, oldAssets, oldPlat, oldLook })
	LookPath = func(string) (string, error) { return "", errors.New("no") }
	const bin = "#!/bin/sh\necho gh\n"
	files := map[string]string{"g/bin/gh": bin, "g/LICENSE": "MIT", "../../fuera": "x"}
	data := map[string][]byte{"g.tar.gz": tarGz(t, files), "g.zip": zipped(t, files)}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		d, ok := data[strings.TrimPrefix(r.URL.Path, "/v"+Version+"/")]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Write(d)
	}))
	defer srv.Close()
	BaseURL = srv.URL
	good := func(f string) Asset { return Asset{f, sum(data[f]), "g/bin/gh", sum([]byte(bin))} }
	badFile, badBin, noBin := good("g.tar.gz"), good("g.tar.gz"), good("g.zip")
	badFile.SHA256, badBin.BinSHA, noBin.Bin = sum(nil), sum(nil), "g/bin/otro"
	Assets = map[string]Asset{"tar": good("g.tar.gz"), "zip": good("g.zip"), "hash": badFile, "hashbin": badBin, "sinbin": noBin,
		"404": {File: "nada.zip"}}

	for _, p := range []string{"hash", "hashbin", "sinbin", "404", "plan9"} {
		dir := t.TempDir()
		t.Setenv("COYOTE_STATE_DIR", dir)
		Platform = p
		if _, err := Install(context.Background()); err == nil {
			t.Errorf("%s: debía fallar", p)
		}
		if left, _ := filepath.Glob(filepath.Join(dir, "bin", "*")); len(left) > 0 {
			t.Errorf("%s: dejó %v", p, left)
		}
	}
	for _, p := range []string{"tar", "zip"} {
		t.Setenv("COYOTE_STATE_DIR", t.TempDir())
		Platform = p
		if _, err := Find(); !errors.Is(err, ErrMissing) {
			t.Fatalf("%s: antes de instalar: %v", p, err)
		}
		got, err := Install(context.Background())
		if err != nil {
			t.Fatalf("%s: %v", p, err)
		}
		if info, err := os.Stat(got); err != nil || info.Mode().Perm() != 0o700 {
			t.Errorf("%s: permisos %v %v", p, info, err)
		}
		if f, err := Find(); err != nil || f != got {
			t.Errorf("%s: Find: %q %v", p, f, err)
		}
		// Una copia cambiada no se corre; instalar de nuevo la repone.
		if err := os.WriteFile(got, []byte("#!/bin/sh\necho otro\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		if _, err := Find(); err == nil || errors.Is(err, ErrMissing) {
			t.Errorf("%s: aceptó una copia cambiada: %v", p, err)
		}
		if _, err := Install(context.Background()); err != nil {
			t.Fatal(err)
		}
		if _, err := Find(); err != nil {
			t.Errorf("%s: tras reponer: %v", p, err)
		}
	}
	// El gh de la persona va primero.
	LookPath = func(string) (string, error) { return "/usr/bin/gh", nil }
	if p, _ := Find(); p != "/usr/bin/gh" {
		t.Errorf("Find: %q", p)
	}
}

func TestEnvDelToken(t *testing.T) {
	base := []string{"PATH=/bin", "GH_TOKEN=viejo", "GITHUB_TOKEN=viejo", "GH_DEBUG=api", "GH_REPO=otro/repo"}
	for host, want := range map[string]string{"github.com": "GH_TOKEN=nuevo", "ghe.acme.test": "GH_ENTERPRISE_TOKEN=nuevo"} {
		c := Client{Repo: Repo{host, "acme", "tienda"}, Token: "nuevo"}
		got := strings.Join(c.env(base), " ")
		if !strings.Contains(got, " "+want) || strings.Contains(got, "viejo") || strings.Contains(got, "GH_DEBUG") || strings.Contains(got, "GH_REPO") {
			t.Errorf("%s: %s", host, got)
		}
	}
}
