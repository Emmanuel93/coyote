package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestPRDePuntaAPunta compila coyote y recorre rama, commit y PR como los
// corre un servicio: sin terminal, con la cuenta propia de coyote y leyendo el
// JSON (ADR-0032). gh es un programa falso; git es el del sistema.
func TestPRDePuntaAPunta(t *testing.T) {
	if testing.Short() {
		t.Skip("compila el binario")
	}
	base := t.TempDir()
	bin := filepath.Join(base, "coyote")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	put := func(p, text string) {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	put(filepath.Join(base, "bin", "gh"), `#!/bin/sh
pr='{"number":3,"url":"https://github.com/acme/tienda/pull/3","title":"t","state":"OPEN","author":{"login":"coyote-acme"},"headRefName":"fix/caso-9","baseRefName":"main"}'
case "$1 $2" in
"repo view") echo '{"defaultBranchRef":{"name":"main"}}' ;;
"pr list") if [ -f "$HOME/abierto" ]; then echo "[$pr]"; else echo '[]'; fi ;;
"pr create") cat > /dev/null; [ "$GH_TOKEN" = "$COYOTE_GITHUB_TOKEN" ] || exit 1; touch "$HOME/abierto"; echo https://github.com/acme/tienda/pull/3 ;;
"pr view") echo "$pr" ;;
*) exit 1 ;;
esac
`)
	put(filepath.Join(base, ".gitconfig"), "[user]\n\tname = Ana Pérez\n\temail = ana@example.com\n")
	root, bare := filepath.Join(base, "tienda"), filepath.Join(base, "tienda.git")
	run := func(want int, stdin, dir, name string, args ...string) string {
		t.Helper()
		cmd := exec.Command(name, args...)
		cmd.Dir, cmd.Stdin = dir, strings.NewReader(stdin)
		cmd.Env = []string{"PATH=" + filepath.Join(base, "bin") + ":" + os.Getenv("PATH"), "HOME=" + base, "XDG_CONFIG_HOME=" + filepath.Join(base, "cfg"),
			"GIT_CONFIG_NOSYSTEM=1", "COYOTE_GITHUB_TOKEN=gho_0123456789abcdefghijklmnop"}
		var errb strings.Builder
		cmd.Stderr = &errb
		out, _ := cmd.Output()
		if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != want {
			t.Fatalf("%s %v: %v, esperaba %d\n%s\n%s", filepath.Base(name), args, cmd.ProcessState, want, out, errb.String())
		}
		return string(out)
	}
	run(0, "", base, "git", "init", "-q", "--bare", "-b", "main", bare)
	run(0, "", base, bin, "init", "tienda", "--type", "backend", "--purpose", "tienda de prueba")
	run(0, "", root, "git", "add", "-A")
	run(0, "", root, bin, "commit", "-m", "chore: adopta coyote")
	// El remoto es una carpeta con forma de URL de GitHub para coyote.
	run(0, "", root, "git", "remote", "add", "origin", "https://github.com/acme/tienda.git")
	run(0, "", root, "git", "config", "url.file://"+bare+".pushInsteadOf", "https://github.com/acme/tienda.git")
	run(0, "", root, bin, "push")

	run(0, "", root, bin, "pr", "branch", "fix/caso-9")
	put(filepath.Join(root, "a.txt"), "a\n")
	run(0, "", root, "git", "add", "-A")
	run(0, "", root, bin, "commit", "-m", "fix(cobros): tope de reintentos")
	for _, created := range []bool{true, false} {
		out := run(0, "Arregla el caso 9.\n", root, bin, "pr", "create", "--body-file", "-", "--json")
		var pr struct {
			Number  int
			URL     string
			Created bool
		}
		if err := json.Unmarshal([]byte(out), &pr); err != nil || pr.Number != 3 || pr.URL == "" || pr.Created != created {
			t.Fatalf("PR %+v (%v), esperaba created=%v\n%s", pr, err, created, out)
		}
	}
	// El gate: leer el PR es libre; crear la rama, el PR o instalar gh pide aprobación.
	hook := func(want int, cmd string) string {
		in, _ := json.Marshal(map[string]any{"tool_name": "Bash", "cwd": root, "tool_input": map[string]any{"command": cmd}})
		return run(want, string(in), root, bin, "gate", "check", "--ide", "claude-code")
	}
	hook(0, "coyote pr status --json")
	for _, c := range []string{"coyote pr branch x", "coyote pr create", "coyote gh install"} {
		hook(2, c)
	}
	if q := run(0, "", root, bin, "approvals"); strings.Count(q, "P-") != 3 {
		t.Errorf("las tres acciones deben quedar en la cola:\n%s", q)
	}
}
