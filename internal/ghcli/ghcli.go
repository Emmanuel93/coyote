// Package ghcli encuentra el GitHub CLI (gh), lo instala si falta y lo corre
// para crear y leer PRs (ADR-0032).
//
// gh sale del PATH de la persona. Si no está, coyote usa su propia copia: una
// versión fija del release oficial, verificada por hash, en la carpeta de
// estado de coyote. No usa sudo, no toca el PATH y no reemplaza un gh que ya
// existe.
package ghcli

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/Emmanuel93/coyote/internal/userdir"
)

// Version es la versión de gh que instala coyote. Subirla es un cambio de
// coyote: se cambian los hashes de Assets con ella.
const Version = "2.89.0"

// ErrMissing indica que no hay gh en el PATH ni una copia de coyote.
var ErrMissing = errors.New("no encuentro gh, el GitHub CLI")

// Asset es el archivo del release oficial para una plataforma.
type Asset struct {
	File   string // nombre del archivo en el release
	SHA256 string // del archivo, el de gh_<versión>_checksums.txt
	Bin    string // ruta de gh dentro del archivo
	BinSHA string // SHA-256 del binario: se comprueba antes de cada uso
}

// Se reemplazan en pruebas.
var (
	// BaseURL es de donde se baja el release.
	BaseURL = "https://github.com/cli/cli/releases/download"
	// Assets son los archivos fijados, por GOOS/GOARCH.
	Assets = map[string]Asset{
		"linux/amd64": {"gh_2.89.0_linux_amd64.tar.gz", "d0422caade520530e76c1c558da47daebaa8e1203d6b7ff10ad7d6faba3490d8",
			"gh_2.89.0_linux_amd64/bin/gh", "540cffbf2146101a713284bc06427efbf370a40756c0356e3a0f8d1e038e7122"},
		"linux/arm64": {"gh_2.89.0_linux_arm64.tar.gz", "9e64a623dfc242990aa5d9b3f507111149c4282f66b68eaad1dc79eeb13b9ce5",
			"gh_2.89.0_linux_arm64/bin/gh", "cd07f11ff1cfe58ecc6c172c06fa2986d5574b1fe7e1e00229632d1f18b4b63d"},
		"darwin/amd64": {"gh_2.89.0_macOS_amd64.zip", "862e21cac6a71f81e7cd6e5127e3cd344f8537441ad2db94cd208319dd17b6e9",
			"gh_2.89.0_macOS_amd64/bin/gh", "b3cbc5defffe19cfe53b60232d325ed2c5cea57f1c1c1140e3e213e3b832a6c6"},
		"darwin/arm64": {"gh_2.89.0_macOS_arm64.zip", "2423d02ec0a2094898c378703a1b28a5846c08700f87461363857cb8cb3fda94",
			"gh_2.89.0_macOS_arm64/bin/gh", "91d2de52d3aa2d87fe6b8baf18f20500031b337885642d2df225134bd0544acf"},
	}
	// Platform es la plataforma de esta máquina.
	Platform = runtime.GOOS + "/" + runtime.GOARCH
	// LookPath busca un programa en el PATH.
	LookPath = exec.LookPath
)

// maxBytes acota la descarga y el binario: gh pesa cerca de 40 MB.
const maxBytes = 200 << 20

// ManagedPath es donde coyote guarda su copia de gh.
func ManagedPath() (string, error) {
	dir, err := userdir.StateDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "bin", "gh-"+Version), nil
}

// Managed devuelve la copia de coyote si existe y sus bytes son los fijados:
// una copia cambiada por otro programa no se corre.
func Managed() (string, error) {
	as, ok := Assets[Platform]
	if !ok {
		return "", ErrMissing
	}
	p, err := ManagedPath()
	if err != nil {
		return "", err
	}
	f, err := os.Open(p)
	if err != nil {
		return "", ErrMissing
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, io.LimitReader(f, maxBytes)); err != nil {
		return "", err
	}
	if hex.EncodeToString(h.Sum(nil)) != as.BinSHA {
		return "", fmt.Errorf("%s no es el gh %s que instaló coyote; corre coyote gh install para reponerlo", p, Version)
	}
	return p, nil
}

// Find devuelve la ruta de gh: el de la persona o la copia de coyote.
func Find() (string, error) {
	if p, err := LookPath("gh"); err == nil {
		return p, nil
	}
	return Managed()
}

// Install baja el gh fijado, comprueba su hash y lo deja en ManagedPath.
func Install(ctx context.Context) (string, error) {
	as, ok := Assets[Platform]
	if !ok {
		return "", fmt.Errorf("coyote no sabe instalar gh en %s; instálalo desde https://cli.github.com", Platform)
	}
	dst, err := ManagedPath()
	if err != nil {
		return "", err
	}
	data, err := download(ctx, BaseURL+"/v"+Version+"/"+as.File)
	if err != nil {
		return "", err
	}
	if got := sum(data); got != as.SHA256 {
		return "", fmt.Errorf("el hash de %s no es el esperado (%s): no se instaló nada", as.File, got)
	}
	bin, err := extract(as, data)
	if err != nil {
		return "", err
	}
	if got := sum(bin); got != as.BinSHA {
		return "", fmt.Errorf("el hash del gh de %s no es el esperado (%s): no se instaló nada", as.File, got)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return "", err
	}
	// Se escribe aparte y se renombra: otro proceso nunca ve un gh a medias.
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".gh-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(bin)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmp.Name(), 0o700)
	}
	if err == nil {
		err = os.Rename(tmp.Name(), dst)
	}
	if err != nil {
		return "", err
	}
	return dst, nil
}

func sum(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func download(ctx context.Context, url string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("no pude bajar gh: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("no pude bajar gh: %s respondió %s", url, resp.Status)
	}
	return readCapped(resp.Body)
}

func readCapped(r io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxBytes+1))
	if err == nil && len(data) > maxBytes {
		err = errors.New("el archivo de gh pesa más de lo esperado")
	}
	return data, err
}

// extract saca solo el binario; nada más del archivo se escribe en el disco.
func extract(as Asset, data []byte) ([]byte, error) {
	if strings.HasSuffix(as.File, ".zip") {
		zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return nil, err
		}
		for _, f := range zr.File {
			if f.Name != as.Bin {
				continue
			}
			rc, err := f.Open()
			if err != nil {
				return nil, err
			}
			defer rc.Close()
			return readCapped(rc)
		}
		return nil, fmt.Errorf("%s no trae %s", as.File, as.Bin)
	}
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil, fmt.Errorf("%s no trae %s", as.File, as.Bin)
		}
		if err != nil {
			return nil, err
		}
		if h.Name == as.Bin && h.Typeflag == tar.TypeReg {
			return readCapped(tr)
		}
	}
}
