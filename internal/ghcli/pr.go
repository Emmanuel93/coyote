package ghcli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

// Repo es un repo de GitHub: host, dueño y nombre.
type Repo struct{ Host, Owner, Name string }

// String es la forma [HOST/]OWNER/REPO que recibe gh, siempre con el host.
func (r Repo) String() string { return r.Host + "/" + r.Owner + "/" + r.Name }

var (
	scpRe  = regexp.MustCompile(`^(?:[^@/:]+@)?([^:/]+):([^/].*)$`)
	hostRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.-]{0,252}$`)
	partRe = regexp.MustCompile(`^[A-Za-z0-9_.][A-Za-z0-9_.-]{0,99}$`)
)

// ParseRepo lee owner/repo, host/owner/repo o la URL de un remoto de git. El
// error no repite la URL: puede llevar un token.
func ParseRepo(s string) (Repo, error) {
	s = strings.TrimSpace(s)
	host, p := "", ""
	switch {
	case strings.Contains(s, "://"):
		u, err := url.Parse(s)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http" && u.Scheme != "ssh" && u.Scheme != "git") {
			return Repo{}, errNotGitHub
		}
		host, p = u.Hostname(), u.Path
	case scpRe.MatchString(s):
		m := scpRe.FindStringSubmatch(s)
		host, p = m[1], m[2]
	default:
		p = s
		if strings.Count(s, "/") == 2 {
			host, p, _ = strings.Cut(s, "/")
		} else {
			host = "github.com"
		}
	}
	host = strings.ToLower(host)
	if host == "ssh.github.com" || host == "www.github.com" {
		host = "github.com"
	}
	owner, name, ok := strings.Cut(strings.Trim(p, "/"), "/")
	name = strings.TrimSuffix(name, ".git")
	if !ok || !hostRe.MatchString(host) || !partRe.MatchString(owner) || !partRe.MatchString(name) || strings.Trim(owner, ".") == "" || strings.Trim(name, ".") == "" {
		return Repo{}, errNotGitHub
	}
	return Repo{host, owner, name}, nil
}

var errNotGitHub = errors.New("no reconozco un repo de GitHub")

// PR es lo que coyote informa de un PR.
type PR struct {
	Number int    `json:"number"`
	URL    string `json:"url"`
	Title  string `json:"title"`
	State  string `json:"state"` // open, closed o merged
	Draft  bool   `json:"draft"`
	Review string `json:"review"` // approved, changes_requested, review_required o "" si nadie la pide
	Author string `json:"author"`
	Head   string `json:"head"`
	Base   string `json:"base"`
	Commit string `json:"commit"`
}

// ghPR es un PR como lo escribe gh --json.
type ghPR struct {
	Number         int
	URL            string
	Title          string
	State          string
	IsDraft        bool
	ReviewDecision string
	Author         struct{ Login string }
	HeadRefName    string
	BaseRefName    string
	HeadRefOid     string
	Cross          bool `json:"isCrossRepository"`
}

const prFields = "number,url,title,state,isDraft,reviewDecision,author,headRefName,baseRefName,headRefOid,isCrossRepository"

func (g ghPR) pr() PR {
	return PR{Number: g.Number, URL: g.URL, Title: g.Title, State: strings.ToLower(g.State), Draft: g.IsDraft,
		Review: strings.ToLower(g.ReviewDecision), Author: g.Author.Login, Head: g.HeadRefName, Base: g.BaseRefName, Commit: g.HeadRefOid}
}

// Client corre gh sobre un repo.
type Client struct {
	Path  string // ruta de gh
	Repo  Repo
	Token string // vacío: gh usa su propia sesión
	// Wait es el ritmo de la cuenta; recibe read o write antes de cada llamada.
	Wait func(kind string) error
}

// run corre gh sin preguntas. El token va por el entorno, nunca en los
// argumentos, que se ven en la lista de procesos.
func (c *Client) run(ctx context.Context, kind, stdin string, args ...string) (string, error) {
	if c.Wait != nil {
		if err := c.Wait(kind); err != nil {
			return "", err
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, c.Path, args...)
	cmd.Env = c.env(os.Environ())
	cmd.Stdin = strings.NewReader(stdin)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = err.Error()
		}
		if c.Token != "" {
			msg = strings.ReplaceAll(msg, c.Token, "****")
		}
		return "", fmt.Errorf("gh %s %s: %s", args[0], args[1], msg)
	}
	return strings.TrimSpace(out.String()), nil
}

func (c *Client) env(base []string) []string {
	drop := map[string]bool{"GH_DEBUG": true, "DEBUG": true, "GH_REPO": true, "GH_FORCE_TTY": true, "CLICOLOR_FORCE": true}
	if c.Token != "" {
		for _, k := range []string{"GH_TOKEN", "GITHUB_TOKEN", "GH_ENTERPRISE_TOKEN", "GITHUB_ENTERPRISE_TOKEN"} {
			drop[k] = true
		}
	}
	var out []string
	for _, kv := range base {
		if k, _, _ := strings.Cut(kv, "="); !drop[k] {
			out = append(out, kv)
		}
	}
	out = append(out, "GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1", "NO_COLOR=1")
	if c.Token != "" {
		key := "GH_ENTERPRISE_TOKEN"
		if c.Repo.Host == "github.com" || strings.HasSuffix(c.Repo.Host, ".ghe.com") {
			key = "GH_TOKEN"
		}
		out = append(out, key+"="+c.Token)
	}
	return out
}

// DefaultBranch es la rama por defecto del repo.
func (c *Client) DefaultBranch(ctx context.Context) (string, error) {
	out, err := c.run(ctx, "read", "", "repo", "view", c.Repo.String(), "--json=defaultBranchRef")
	if err != nil {
		return "", err
	}
	var v struct{ DefaultBranchRef struct{ Name string } }
	if err := json.Unmarshal([]byte(out), &v); err != nil || v.DefaultBranchRef.Name == "" {
		return "", errors.New("gh no dijo la rama por defecto; usa --base")
	}
	return v.DefaultBranchRef.Name, nil
}

// Find busca el PR de una rama del propio repo: el abierto y, si no hay, el
// más nuevo de los cerrados o unidos. base vacía admite cualquier base. Sin
// PR devuelve nil.
func (c *Client) Find(ctx context.Context, head, base string) (*PR, error) {
	args := []string{"pr", "list", "--repo=" + c.Repo.String(), "--head=" + head, "--state=all", "--limit=100", "--json=" + prFields}
	if base != "" {
		args = append(args, "--base="+base)
	}
	out, err := c.run(ctx, "read", "", args...)
	if err != nil {
		return nil, err
	}
	var list []ghPR
	if err := json.Unmarshal([]byte(out), &list); err != nil {
		return nil, fmt.Errorf("respuesta inesperada de gh pr list: %w", err)
	}
	var best *PR
	for _, g := range list {
		// La rama de un fork puede llamarse igual: no es la nuestra.
		if g.Cross || g.HeadRefName != head {
			continue
		}
		p := g.pr()
		open, bestOpen := p.State == "open", best != nil && best.State == "open"
		if best == nil || (open && !bestOpen) || (open == bestOpen && p.Number > best.Number) {
			best = &p
		}
	}
	return best, nil
}

var prURLRe = regexp.MustCompile(`https://\S+/pull/(\d+)`)

// Create abre el PR. La rama ya tiene que estar publicada. Si el PR se abrió
// pero no se pudo leer de vuelta, devuelve lo que se sabe de él: decir que
// falló haría que alguien lo abriera otra vez.
func (c *Client) Create(ctx context.Context, head, base, title, body string, draft bool) (*PR, error) {
	args := []string{"pr", "create", "--repo=" + c.Repo.String(), "--head=" + head, "--base=" + base, "--title=" + title, "--body-file=-"}
	if draft {
		args = append(args, "--draft")
	}
	out, err := c.run(ctx, "write", body, args...)
	if err != nil {
		return nil, err
	}
	m := prURLRe.FindStringSubmatch(out)
	if m == nil {
		return nil, fmt.Errorf("gh pr create no devolvió la URL del PR; revisa los PR de %s antes de repetir", c.Repo)
	}
	p := &PR{URL: m[0], Title: title, State: "open", Draft: draft, Head: head, Base: base}
	fmt.Sscan(m[1], &p.Number)
	if out, err := c.run(ctx, "read", "", "pr", "view", m[0], "--json="+prFields); err == nil {
		var g ghPR
		if json.Unmarshal([]byte(out), &g) == nil && g.Number == p.Number {
			full := g.pr()
			p = &full
		}
	}
	return p, nil
}
