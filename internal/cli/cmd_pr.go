package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Emmanuel93/coyote/internal/attribution"
	"github.com/Emmanuel93/coyote/internal/auth"
	"github.com/Emmanuel93/coyote/internal/ccf"
	"github.com/Emmanuel93/coyote/internal/ghcli"
	"github.com/Emmanuel93/coyote/internal/gitx"
	"github.com/Emmanuel93/coyote/internal/secrets"
)

const (
	maxPRTitle = 256   // GitHub no acepta un título más largo
	maxPRBody  = 65536 // ni una descripción más larga
	maxPRFiles = 30    // archivos que nombra la descripción armada
)

func cmdGH(a *app, args []string) error {
	if len(args) == 0 {
		return fail(2, "uso: coyote gh status | install")
	}
	fs := a.flags("gh "+args[0], "")
	pos, err := parseArgs(fs, args[1:])
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return fail(2, "coyote gh %s no recibe argumentos", args[0])
	}
	switch args[0] {
	case "status":
		p, err := ghcli.Find()
		if err != nil {
			return fail(1, "%v; lo instala coyote gh install (gh %s, verificado por hash)", err, ghcli.Version)
		}
		fmt.Fprintf(a.stdout, "gh: %s\n", p)
		if t, src, err := auth.Token("github.com"); err == nil {
			fmt.Fprintf(a.stdout, "cuenta de github.com: %s (%s)\n", auth.Mask(t), src)
		} else {
			fmt.Fprintf(a.stdout, "cuenta de github.com: %v\n", err)
		}
		return nil
	case "install":
		if p, err := ghcli.Find(); err == nil {
			fmt.Fprintf(a.stdout, "gh ya está: %s\n", p)
			return nil
		}
		_, err := a.installGH()
		return err
	}
	return fail(2, "subcomando desconocido %q; usa status o install", args[0])
}

func (a *app) installGH() (string, error) {
	fmt.Fprintf(a.stderr, "gh no está: instalo gh %s del release oficial, verificado por hash, en la carpeta de coyote\n", ghcli.Version)
	p, err := ghcli.Install(context.Background())
	if err != nil {
		return "", fail(1, "%v", err)
	}
	fmt.Fprintf(a.stderr, "gh instalado en %s\n", p)
	return p, nil
}

func cmdPR(a *app, args []string) error {
	if len(args) == 0 {
		return fail(2, "uso: coyote pr branch <nombre> | create | status")
	}
	switch args[0] {
	case "branch":
		return prBranch(a, args[1:])
	case "create":
		return prCreate(a, args[1:])
	case "status":
		return prStatus(a, args[1:])
	}
	return fail(2, "subcomando desconocido %q; usa branch, create o status (aprobar y unir se hace en GitHub)", args[0])
}

// prBranch deja a la persona en la rama de trabajo. Repetirlo no falla: si la
// rama ya existe, cambia a ella.
func prBranch(a *app, args []string) error {
	fs := a.flags("pr branch", "<nombre> [--from REF]")
	from := fs.String("from", "", "commit o rama de donde sale (por defecto, HEAD)")
	pos, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return fail(2, "uso: coyote pr branch <nombre> [--from REF]")
	}
	root, _, err := a.project()
	if err != nil {
		return err
	}
	name := pos[0]
	if _, err := gitx.Run(root, "check-ref-format", "refs/heads/"+name); err != nil || strings.HasPrefix(name, "-") || name == "HEAD" {
		return fail(2, "nombre de rama inválido %q", name)
	}
	if protectedBranch(name) {
		return fail(1, "%s es una rama protegida; usa una de trabajo, por ejemplo fix/%s", name, "descripcion")
	}
	if !gitx.HasCommits(root) {
		return fail(1, "el repo no tiene commits; haz el primero antes de crear una rama")
	}
	if gitx.Branch(root) == name {
		fmt.Fprintf(a.stdout, "ya estás en %s\n", name)
		return nil
	}
	if _, err := gitx.Run(root, "rev-parse", "--verify", "-q", "refs/heads/"+name); err == nil {
		if _, err := gitx.Run(root, "switch", "--no-guess", name); err != nil {
			return fail(1, "no pude cambiar a %s: %v", name, err)
		}
		fmt.Fprintf(a.stdout, "%s ya existía; estás en ella (%s)\n", name, gitx.HeadShort(root))
		return nil
	}
	start := "HEAD"
	if *from != "" {
		if start, err = gitx.Run(root, "rev-parse", "--verify", "-q", "--end-of-options", *from+"^{commit}"); err != nil {
			return fail(1, "no encuentro %q; si es una rama remota, trae los cambios con git fetch", *from)
		}
	}
	if _, err := gitx.Run(root, "switch", "--no-track", "-c", name, start); err != nil {
		return fail(1, "no pude crear %s: %v", name, err)
	}
	fmt.Fprintf(a.stdout, "rama %s creada desde %s\n", name, gitx.HeadShort(root))
	return nil
}

// prTarget resuelve el repo de GitHub, gh y la credencial. install permite
// instalar gh si falta.
func (a *app) prTarget(root, remote, repo string, install bool) (*ghcli.Client, error) {
	var target ghcli.Repo
	var err error
	if repo != "" {
		if target, err = ghcli.ParseRepo(repo); err != nil {
			return nil, fail(2, "--repo inválido; usa owner/repo o host/owner/repo")
		}
	} else {
		u, err := gitx.Run(root, "remote", "get-url", "--", remote)
		if err != nil {
			return nil, fail(1, "no existe el remoto %q", remote)
		}
		if target, err = ghcli.ParseRepo(u); err != nil {
			return nil, fail(1, "el remoto %s no apunta a un repo de GitHub que reconozca; usa --repo owner/repo", remote)
		}
	}
	path, err := ghcli.Find()
	if err != nil {
		if !install {
			return nil, fail(1, "%v; instálalo con coyote gh install (un agente necesita aprobación: coyote propose --bash \"coyote gh install\")", err)
		}
		if path, err = a.installGH(); err != nil {
			return nil, err
		}
	}
	tok, _, err := auth.Token(target.Host)
	if errors.Is(err, auth.ErrNoToken) {
		return nil, fail(1, "gh está, pero falta la cuenta de %s: corre %s auth login --hostname %s, o define COYOTE_GITHUB_TOKEN para la cuenta propia de coyote", target.Host, path, target.Host)
	} else if err != nil {
		return nil, fail(1, "%v", err)
	}
	lim, err := a.limiter("", target.Host)
	if err != nil {
		return nil, err
	}
	return &ghcli.Client{Path: path, Repo: target, Token: tok, Wait: func(kind string) error {
		_, err := lim.Wait(kind)
		return err
	}}, nil
}

// prOut es la salida --json de create y status; solo crece (ADR-0026).
type prOut struct {
	ghcli.PR
	Repo    string `json:"repo"`
	Created bool   `json:"created"`
}

func (a *app) printPR(c *ghcli.Client, p *ghcli.PR, created, asJSON bool) error {
	if asJSON {
		enc := json.NewEncoder(a.stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(prOut{PR: *p, Repo: c.Repo.String(), Created: created})
	}
	state := p.State
	if p.Draft {
		state += ", borrador"
	}
	if p.Review != "" {
		state += ", " + p.Review
	}
	fmt.Fprintf(a.stdout, "PR #%d (%s): %s\n%s\n%s → %s\n", p.Number, state, p.Title, p.URL, p.Head, p.Base)
	return nil
}

func prStatus(a *app, args []string) error {
	fs := a.flags("pr status", "[--remote origin] [--repo R] [--base B] [--json]")
	remote := fs.String("remote", "origin", "remoto de git")
	repo := fs.String("repo", "", "repo de GitHub (owner/repo), si el remoto no lo dice")
	base := fs.String("base", "", "solo el PR contra esta rama")
	asJSON := fs.Bool("json", false, "salida JSON")
	pos, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return fail(2, "coyote pr status lee el PR de la rama actual; no recibe argumentos")
	}
	root, _, err := a.project()
	if err != nil {
		return err
	}
	// status es lectura libre en el gate: nunca instala gh.
	c, err := a.prTarget(root, *remote, *repo, false)
	if err != nil {
		return err
	}
	branch := gitx.Branch(root)
	p, err := c.Find(context.Background(), branch, *base)
	if err != nil {
		return fail(1, "%v", err)
	}
	if p == nil {
		return fail(1, "%s no tiene PR en %s", branch, c.Repo)
	}
	return a.printPR(c, p, false, *asJSON)
}

func prCreate(a *app, args []string) error {
	fs := a.flags("pr create", "[--base B] [--title T] [--body-file F] [--sign NOMBRE] [--draft] [--agent A] [--json] [--dry-run]")
	remote := fs.String("remote", "origin", "remoto de git")
	repo := fs.String("repo", "", "repo de GitHub (owner/repo), si el remoto no lo dice")
	base := fs.String("base", "", "rama que recibe el cambio (por defecto, la del repo)")
	title := fs.String("title", "", "título (por defecto, el del primer commit)")
	bodyFile := fs.String("body-file", "", "archivo con la descripción, o - para la entrada estándar (por defecto se arma con los commits)")
	sign := fs.String("sign", "", "cierra la descripción con esta firma y la fecha y hora, por ejemplo \"Coyote RAG\"")
	draft := fs.Bool("draft", false, "abre el PR como borrador")
	agent := fs.String("agent", "", "agente que lo abre a nombre de la persona")
	asJSON := fs.Bool("json", false, "salida JSON con número, URL y estado")
	dry := fs.Bool("dry-run", false, "revisa y muestra el PR, sin publicar ni abrir nada")
	pos, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return fail(2, "coyote pr create abre el PR de la rama actual; no recibe argumentos")
	}
	root, cfg, err := a.project()
	if err != nil {
		return err
	}
	if !gitx.IsRepo(root) || !gitx.HasCommits(root) {
		return fail(1, "no hay commits que publicar")
	}
	head := gitx.Branch(root)
	if head == "(detached)" || protectedBranch(head) {
		return fail(1, "un PR sale de una rama de trabajo y estás en %s; crea una con coyote pr branch <nombre>", head)
	}
	if *agent, err = a.agentFor(root, *agent); err != nil {
		return err
	}
	// Una persona que pide el PR pide también lo que hace falta para abrirlo.
	// Un agente no: instalar un programa es otra acción, con su aprobación.
	c, err := a.prTarget(root, *remote, *repo, *agent == "" && !*dry)
	if err != nil {
		return err
	}
	ctx := context.Background()
	if *base == "" {
		if *base, err = c.DefaultBranch(ctx); err != nil {
			return fail(1, "%v", err)
		}
	}
	if *base == head {
		return fail(1, "la rama y la base son la misma: %s", head)
	}
	baseRef := "refs/remotes/" + *remote + "/" + *base
	if _, err := gitx.Run(root, "rev-parse", "--verify", "-q", baseRef); err != nil {
		return fail(1, "no encuentro %s/%s en este clon; corre git fetch %s", *remote, *base, *remote)
	}
	commits, err := gitx.Log(root, maxOutgoing, false, baseRef+"..HEAD")
	if err != nil {
		return err
	}
	if len(commits) == 0 {
		return fail(1, "%s no tiene commits que no estén en %s/%s", head, *remote, *base)
	}
	if n := prDirty(root); n > 0 {
		fmt.Fprintf(a.stderr, "aviso: %d rutas con cambios sin commit no van en el PR\n", n)
	}

	prTitle, body := strings.TrimSpace(*title), ""
	if prTitle == "" {
		prTitle = commits[len(commits)-1].Subject
	}
	if *bodyFile != "" {
		if body, err = a.prBodyFile(*bodyFile); err != nil {
			return err
		}
	} else if body, err = prBody(root, baseRef, commits); err != nil {
		return err
	}
	if s := strings.TrimSpace(*sign); s != "" {
		if strings.ContainsAny(s, "\r\n") || len([]rune(s)) > 80 {
			return fail(2, "--sign es una sola línea de hasta 80 caracteres")
		}
		// R15 mira frases como "generado con X": la firma puede nombrar a
		// coyote, no a un modelo ni a un asistente.
		attr, err := attribution.Default()
		if err != nil {
			return err
		}
		if _, ai := attr.AIIdentity(s, ""); ai || len(attr.Check("Generated with "+s, true)) > 0 {
			return fail(1, "R15: la firma nombra una herramienta de IA (%s)", s)
		}
		body = strings.TrimRight(body, "\n") + "\n\n---\nAbierto con " + s + " · " + a.now().Local().Format("2006-01-02 15:04 MST") + "\n"
	}
	if err := prCheckText(prTitle, body); err != nil {
		return err
	}

	existing, err := c.Find(ctx, head, *base)
	if err != nil {
		return fail(1, "%v", err)
	}
	headSHA, err := gitx.Run(root, "rev-parse", "HEAD")
	if err != nil {
		return err
	}
	if existing != nil && existing.State != "open" {
		if existing.State == "closed" && existing.Commit == headSHA {
			return fail(1, "una persona cerró el PR #%d de estos mismos commits sin unirlo: %s; reábrelo en GitHub o agrega un commit", existing.Number, existing.URL)
		}
		existing = nil
	}

	pushArgs := []string{"--remote", *remote, "--agent", *agent}
	if *dry {
		pushArgs = append(pushArgs, "--dry-run")
	}
	// Con --json la salida es solo el JSON: lo que diga push va a la de errores.
	quiet := *a
	quiet.stdout, quiet.rawOut = a.stderr, a.rawErr
	if err := cmdPush(&quiet, pushArgs); err != nil {
		return err
	}
	if *dry {
		if existing != nil {
			fmt.Fprintf(a.stdout, "el PR ya existe: %s\n", existing.URL)
			return nil
		}
		fmt.Fprintf(a.stdout, "(dry-run: no se abrió nada)\n%s → %s en %s\n\n%s\n\n%s\n", head, *base, c.Repo, prTitle, body)
		return nil
	}
	if remoteSHA, err := gitx.Run(root, "rev-parse", "--verify", "-q", "refs/remotes/"+*remote+"/"+head); err != nil || remoteSHA != headSHA {
		// push no publica una rama cuyos commits ya están en otra del remoto.
		return fail(1, "%s no quedó publicada en %s; publícala con git push -u %s %s y repite", head, *remote, *remote, head)
	}
	if existing != nil {
		// Los commits nuevos ya llegaron al PR; su título y su descripción
		// pueden tener ediciones de una persona, así que no se tocan.
		fmt.Fprintln(a.stderr, "el PR ya existía: no se abrió otro")
		return a.printPR(c, existing, false, *asJSON)
	}
	p, err := c.Create(ctx, head, *base, prTitle, body, *draft)
	if err != nil {
		// Dos corridas a la vez: GitHub acepta una y la otra encuentra su PR.
		if other, ferr := c.Find(ctx, head, *base); ferr == nil && other != nil && other.State == "open" {
			return a.printPR(c, other, false, *asJSON)
		}
		return fail(1, "la rama quedó publicada, pero el PR no se abrió: %v", err)
	}
	what := fmt.Sprintf("abre el PR %d de %s a %s", p.Number, head, *base)
	if err := a.recordSync(root, cfg.Name, *agent, ccf.ShortWhat(what, ccf.MaxWhatWords),
		[]string{"pr:" + strconv.Itoa(p.Number), "sha:" + gitx.HeadShort(root)}, "ok"); err != nil {
		fmt.Fprintf(a.stderr, "aviso: el PR está abierto, pero el evento no quedó en el ledger: %v\n", err)
	}
	if p.Author != "" {
		fmt.Fprintf(a.stderr, "el PR es de @%s: GitHub no deja que esa cuenta lo apruebe\n", p.Author)
	}
	return a.printPR(c, p, true, *asJSON)
}

// prDirty cuenta las rutas sin commit, sin el ledger, que push acaba de
// escribir y entra en el siguiente commit.
func prDirty(root string) int {
	out, err := gitx.Run(root, "status", "--porcelain", "--", ".", ":(exclude)coyote/ledger")
	if err != nil || strings.TrimSpace(out) == "" {
		return 0
	}
	return len(strings.Split(out, "\n"))
}

func (a *app) prBodyFile(name string) (string, error) {
	var r io.Reader = a.stdin
	if name != "-" {
		p := name
		if !filepath.IsAbs(p) {
			wd, err := a.workdir()
			if err != nil {
				return "", err
			}
			p = filepath.Join(wd, p)
		}
		if info, err := os.Stat(p); err != nil || !info.Mode().IsRegular() {
			return "", fail(1, "no puedo leer la descripción en %s", name)
		}
		f, err := os.Open(p)
		if err != nil {
			return "", fail(1, "no puedo leer la descripción en %s", name)
		}
		defer f.Close()
		r = f
	}
	data, err := io.ReadAll(io.LimitReader(r, 4*maxPRBody+1))
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(string(data)) == "" {
		return "", fail(1, "la descripción está vacía")
	}
	return string(data), nil
}

// prBody arma la descripción con lo que dicen los commits y los archivos.
func prBody(root, baseRef string, commits []gitx.Commit) (string, error) {
	var b strings.Builder
	b.WriteString("## Qué cambia\n\n")
	for i := len(commits) - 1; i >= 0; i-- { // del más viejo al más nuevo
		fmt.Fprintf(&b, "- %s (%s)\n", commits[i].Subject, commits[i].Short())
		if len(commits) == 1 {
			if text := strings.TrimSpace(commits[i].Body); text != "" {
				b.WriteString("\n" + text + "\n")
			}
		}
	}
	out, err := gitx.Run(root, "diff", "--name-only", "-z", baseRef+"...HEAD")
	if err != nil {
		return "", err
	}
	files := strings.Split(strings.Trim(out, "\x00"), "\x00")
	if files[0] == "" {
		return b.String(), nil
	}
	fmt.Fprintf(&b, "\n## Archivos (%d)\n\n", len(files))
	for i, f := range files {
		if i == maxPRFiles {
			fmt.Fprintf(&b, "- … y %d más\n", len(files)-maxPRFiles)
			break
		}
		fmt.Fprintf(&b, "- `%s`\n", strings.ReplaceAll(f, "`", "'"))
	}
	return b.String(), nil
}

// prCheckText aplica al título y a la descripción lo que ya vale para los
// commits: tamaño, sin atribución a IA (R15) y sin secretos escritos (R18).
func prCheckText(title, body string) error {
	if title == "" || strings.ContainsAny(title, "\r\n") {
		return fail(2, "el título del PR es una sola línea con texto")
	}
	if n := len([]rune(title)); n > maxPRTitle {
		return fail(1, "el título tiene %d caracteres; GitHub acepta %d", n, maxPRTitle)
	}
	if n := len([]rune(body)); n > maxPRBody {
		return fail(1, "la descripción tiene %d caracteres; GitHub acepta %d (usa --body-file con un resumen)", n, maxPRBody)
	}
	attr, err := attribution.Default()
	if err != nil {
		return err
	}
	if found := attr.Check(title+"\n"+body, true); len(found) > 0 {
		return fail(1, "R15: el título o la descripción llevan atribución a herramientas de IA (%s): %s", found[0].PatternID, shortText(found[0].Text, 80))
	}
	if found := secrets.Scan("descripción", title+"\n"+body); len(found) > 0 {
		return fail(1, "R18: el título o la descripción llevan un secreto escrito (%s); quítalo y rótalo", found[0].Kind)
	}
	return nil
}
