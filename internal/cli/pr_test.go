package cli

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/Emmanuel93/coyote/internal/ghcli"
)

// fakeGH imita lo que coyote usa de gh. Guarda los PR en $FAKE_GH/list.json,
// lo que recibió en args y body, y el token en token.
const fakeGH = `#!/bin/sh
cd "$FAKE_GH" || exit 9
echo "$*" >> args
echo "$GH_TOKEN" > token
case "$1 $2" in
"repo view") echo '{"defaultBranchRef":{"name":"main"}}' ;;
"pr list") if [ -f list.json ]; then cat list.json; else echo '[]'; fi ;;
"pr view") sed 's/^\[//; s/\]$//' list.json ;;
"pr create")
  cat > body
  if [ -f race.json ]; then mv race.json list.json; echo "a pull request already exists" >&2; exit 1; fi
  if [ -f fail ]; then echo "HTTP 403 con $GH_TOKEN" >&2; exit 1; fi
  cp next.json list.json
  echo "https://github.com/acme/tienda/pull/7" ;;
*) echo "inesperado: $*" >&2; exit 1 ;;
esac
`

const fakeToken = "gho_0123456789abcdefghijklmnop"

type prEnv struct {
	t                      *testing.T
	root, bare, state, bin string
}

// prSetup deja un proyecto publicado en main, con un gh falso en el PATH.
func prSetup(t *testing.T) prEnv {
	base := setup(t)
	noPace(t)
	e := prEnv{t, filepath.Join(base, "tienda"), filepath.Join(base, "tienda.git"), filepath.Join(base, "gh"), filepath.Join(base, "bin")}
	for _, d := range []string{e.state, e.bin} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	e.write(filepath.Join(e.bin, "gh"), fakeGH)
	e.write(filepath.Join(e.state, "next.json"), prJSON("OPEN", "x", 7))
	t.Setenv("FAKE_GH", e.state)
	t.Setenv("PATH", e.bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("COYOTE_GITHUB_TOKEN", fakeToken)
	git(t, base, "init", "-q", "--bare", "-b", "main", e.bare)
	must(t, run(t, base, "", "init", "tienda", "--type", "backend", "--purpose", "tienda de prueba"), 0, "init")
	git(t, e.root, "add", "-A")
	must(t, run(t, e.root, "", "commit", "-m", "chore: adopta coyote"), 0, "commit")
	git(t, e.root, "remote", "add", "origin", "file://"+e.bare)
	must(t, run(t, e.root, "", "push"), 0, "push")
	return e
}

func (e prEnv) write(p, s string) {
	e.t.Helper()
	if err := os.WriteFile(p, []byte(s), 0o755); err != nil {
		e.t.Fatal(err)
	}
}

func (e prEnv) commit(file, msg string) {
	e.t.Helper()
	e.write(filepath.Join(e.root, file), msg+"\n")
	git(e.t, e.root, "add", "-A")
	must(e.t, run(e.t, e.root, "", "commit", "-m", msg), 0, "commit")
}

func (e prEnv) calls(sub string) int {
	data, _ := os.ReadFile(filepath.Join(e.state, "args"))
	return strings.Count(string(data), sub)
}

func (e prEnv) create(args ...string) result {
	return run(e.t, e.root, "", append([]string{"pr", "create", "--repo", "acme/tienda"}, args...)...)
}

func (e prEnv) published(branch string) bool {
	return strings.TrimSpace(git(e.t, e.bare, "for-each-ref", "refs/heads/"+branch)) != ""
}

func prJSON(state, sha string, n int) string {
	b, _ := json.Marshal([]map[string]any{{"number": n, "url": "https://github.com/acme/tienda/pull/7", "title": "fix(cobros): tope", "state": state,
		"isDraft": false, "reviewDecision": "REVIEW_REQUIRED", "author": map[string]any{"login": "coyote-acme"}, "headRefName": "fix/caso-12",
		"baseRefName": "main", "headRefOid": sha, "isCrossRepository": false}})
	return string(b)
}

func TestPRDeLaRamaAlEnlace(t *testing.T) {
	e := prSetup(t)
	// Desde main no hay PR; una rama protegida o mal escrita no se crea.
	must(t, e.create(), 1, "create en main")
	for _, b := range []string{"main", "release/1.0", "Main"} {
		must(t, run(t, e.root, "", "pr", "branch", b), 1, "rama protegida "+b)
	}
	must(t, run(t, e.root, "", "pr", "branch", "a..b"), 2, "rama inválida")
	must(t, run(t, e.root, "", "pr", "branch", "x", "--from", "--orphan"), 1, "--from como opción")
	must(t, run(t, e.root, "", "pr", "branch", "fix/caso-12"), 0, "branch")
	must(t, run(t, e.root, "", "pr", "branch", "fix/caso-12"), 0, "branch repetida")
	git(t, e.root, "switch", "-q", "main")
	must(t, run(t, e.root, "", "pr", "branch", "fix/caso-12"), 0, "branch existente")

	must(t, e.create(), 1, "sin commits propios")
	e.commit("a.txt", "fix(cobros): tope de reintentos")
	e.commit("b.txt", "test(cobros): cubre el tope")
	e.write(filepath.Join(e.root, "suelto.txt"), "x")

	r := e.create("--dry-run")
	must(t, r, 0, "dry-run")
	if e.published("fix/caso-12") || e.calls("pr create") != 0 || !strings.Contains(r.stdout, "fix(cobros): tope de reintentos\n") {
		t.Fatalf("dry-run publicó o no mostró el PR:\n%s", r.stdout)
	}

	r = e.create("--json", "--sign", "Coyote RAG")
	must(t, r, 0, "create")
	var got map[string]any
	if err := json.Unmarshal([]byte(r.stdout), &got); err != nil {
		t.Fatalf("la salida no es solo JSON: %v\n%s", err, r.stdout)
	}
	for k, want := range map[string]any{"number": 7.0, "url": "https://github.com/acme/tienda/pull/7", "state": "open", "created": true,
		"author": "coyote-acme", "review": "review_required", "repo": "github.com/acme/tienda", "base": "main"} {
		if got[k] != want {
			t.Errorf("%s = %v, esperaba %v", k, got[k], want)
		}
	}
	if !e.published("fix/caso-12") {
		t.Error("la rama no quedó publicada")
	}
	if !strings.Contains(r.stderr, "1 rutas con cambios sin commit") || !strings.Contains(r.stderr, "@coyote-acme") {
		t.Errorf("avisos:\n%s", r.stderr)
	}
	args := readFile(t, filepath.Join(e.state, "args"))
	if !strings.Contains(args, "--title=fix(cobros): tope de reintentos") || strings.Contains(args, fakeToken) {
		t.Errorf("argumentos de gh:\n%s", args)
	}
	if tok := readFile(t, filepath.Join(e.state, "token")); strings.TrimSpace(tok) != fakeToken {
		t.Errorf("gh no usó COYOTE_GITHUB_TOKEN: %q", tok)
	}
	body := readFile(t, filepath.Join(e.state, "body"))
	for _, want := range []string{"tope de reintentos", "cubre el tope", "`a.txt`", "`b.txt`"} {
		if !strings.Contains(body, want) {
			t.Errorf("la descripción no trae %q:\n%s", want, body)
		}
	}
	if !regexp.MustCompile(`\n---\nAbierto con Coyote RAG · \d{4}-\d\d-\d\d \d\d:\d\d \S+\n$`).MatchString(body) {
		t.Errorf("firma:\n%s", body)
	}
	if !strings.Contains(ledgerText(t, e.root), "pr:7") {
		t.Error("el PR no quedó en el ledger")
	}

	// Repetir devuelve el mismo PR; un commit nuevo llega a él.
	e.commit("c.txt", "fix(cobros): otro caso")
	r = e.create("--json")
	must(t, r, 0, "create repetido")
	if !strings.Contains(r.stdout, `"created": false`) || e.calls("pr create") != 1 {
		t.Errorf("abrió otro PR:\n%s", r.stdout)
	}
	if a, b := git(t, e.root, "rev-parse", "HEAD"), git(t, e.bare, "rev-parse", "fix/caso-12"); a != b {
		t.Error("el commit nuevo no llegó a la rama")
	}
	r = run(t, e.root, "", "pr", "status", "--repo", "acme/tienda")
	must(t, r, 0, "status")
	if !strings.Contains(r.stdout, "PR #7 (open, review_required)") {
		t.Errorf("status:\n%s", r.stdout)
	}
}

func TestPRRechazos(t *testing.T) {
	e := prSetup(t)
	must(t, run(t, e.root, "", "pr", "create"), 1, "el remoto no es de GitHub")
	must(t, run(t, e.root, "", "pr", "branch", "fix/caso-12"), 0, "branch")
	e.commit("a.txt", "fix: tope")
	desc := filepath.Join(t.TempDir(), "d.md")
	for what, text := range map[string]string{"vacía": " \n", "R15": "Arregla el tope.\n\n" + aiFooter,
		"R18": "usa " + "ghp_" + "aB3dE5fG7hJ9kL1mN3pQ5rS7tU9vW1xY3zA5", "larga": strings.Repeat("a", maxPRBody+1)} {
		e.write(desc, text)
		if r := e.create("--body-file", desc); r.code != 1 || strings.Contains(r.stderr, "aB3dE5") {
			t.Errorf("descripción %s: %d %s", what, r.code, r.stderr)
		}
	}
	must(t, e.create("--title", "uno\ndos"), 2, "título de dos líneas")
	must(t, e.create("--sign", "Cla"+"ude Code"), 1, "firma de una herramienta de IA")
	must(t, e.create("--sign", "a\nb"), 2, "firma de dos líneas")
	must(t, e.create("--base", "no-existe"), 1, "base que no existe")
	if e.published("fix/caso-12") {
		t.Fatal("un rechazo publicó la rama")
	}
	// Una persona cerró el PR de estos commits: repetir no lo reabre.
	sha := strings.TrimSpace(git(t, e.root, "rev-parse", "HEAD"))
	list := filepath.Join(e.state, "list.json")
	e.write(list, prJSON("CLOSED", sha, 7))
	if r := e.create(); r.code != 1 || !strings.Contains(r.stderr, "cerró el PR #7") {
		t.Fatalf("PR cerrado: %d %s", r.code, r.stderr)
	}
	if err := os.Remove(list); err != nil {
		t.Fatal(err)
	}
	// Un fallo de gh se dice, sin el token.
	e.write(filepath.Join(e.state, "fail"), "")
	if r := e.create(); r.code != 1 || !strings.Contains(r.stderr, "403") || strings.Contains(r.stderr, fakeToken) {
		t.Fatalf("fallo de gh: %d %s", r.code, r.stderr)
	}
	// Otra corrida lo abrió entre la búsqueda y la creación.
	e.write(filepath.Join(e.state, "race.json"), prJSON("OPEN", sha, 7))
	if r := e.create("--json"); r.code != 0 || !strings.Contains(r.stdout, `"created": false`) {
		t.Fatalf("carrera: %d %s", r.code, r.stderr)
	}
}

func TestPRInstalaGH(t *testing.T) {
	e := prSetup(t)
	must(t, run(t, e.root, "", "pr", "branch", "fix/caso-12"), 0, "branch")
	e.commit("a.txt", "fix: tope")

	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	tw := tar.NewWriter(gz)
	_ = tw.WriteHeader(&tar.Header{Name: "g/bin/gh", Mode: 0o755, Size: int64(len(fakeGH)), Typeflag: tar.TypeReg})
	_, _ = tw.Write([]byte(fakeGH))
	tw.Close()
	gz.Close()
	hash := func(d []byte) string { h := sha256.Sum256(d); return hex.EncodeToString(h[:]) }
	downloads := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		downloads++
		_, _ = w.Write(b.Bytes())
	}))
	defer srv.Close()
	oldURL, oldAssets, oldLook := ghcli.BaseURL, ghcli.Assets, ghcli.LookPath
	t.Cleanup(func() { ghcli.BaseURL, ghcli.Assets, ghcli.LookPath = oldURL, oldAssets, oldLook })
	ghcli.BaseURL = srv.URL
	ghcli.Assets = map[string]ghcli.Asset{ghcli.Platform: {File: "g.tar.gz", SHA256: hash(b.Bytes()), Bin: "g/bin/gh", BinSHA: hash([]byte(fakeGH))}}
	ghcli.LookPath = func(string) (string, error) { return "", errors.New("no") }

	// Ni leer, ni un dry-run, ni un agente instalan nada.
	must(t, run(t, e.root, "", "gh", "status"), 1, "gh status")
	must(t, run(t, e.root, "", "pr", "status", "--repo", "acme/tienda"), 1, "pr status")
	must(t, e.create("--dry-run"), 1, "dry-run")
	if r := e.create("--agent", "coyote-dev"); r.code != 1 || !strings.Contains(r.stderr, "coyote gh install") {
		t.Fatalf("agente: %d %s", r.code, r.stderr)
	}
	t.Setenv("CLAUDECODE", "1")
	must(t, e.create(), 1, "sesión de agente")
	t.Setenv("CLAUDECODE", "")
	if downloads != 0 || e.published("fix/caso-12") {
		t.Fatalf("instaló o publicó sin una persona (%d descargas)", downloads)
	}
	// La persona lo pide: se instala una vez y se usa.
	must(t, e.create(), 0, "create instala gh")
	must(t, e.create(), 0, "create de nuevo")
	must(t, run(t, e.root, "", "gh", "install"), 0, "gh install con gh")
	r := run(t, e.root, "", "gh", "status")
	must(t, r, 0, "gh status")
	if downloads != 1 || !strings.Contains(r.stdout, "gh-"+ghcli.Version) || strings.Contains(r.stdout, fakeToken) {
		t.Errorf("%d descargas\n%s", downloads, r.stdout)
	}
}
