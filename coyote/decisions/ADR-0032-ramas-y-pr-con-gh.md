---
status: proposed
date: 2026-12-24
deciders: "@eramirezhdez"
---
# ADR-0032: Coyote crea la rama y el PR con gh

## Contexto y problema
Coyote revisa y publica una rama (`coyote push`), pero abrir el PR queda fuera: la persona o el agente salen a la web o arman un `gh pr create` a mano, sin las revisiones de R15 y R18 sobre la descripción y sin registro en el ledger. La persona pidió que coyote use `gh`, que lo instale si falta y que haga en GitHub lo que haga falta: la rama, el PR y su descripción. La aprobación del cambio ocurre en GitHub, y otro servicio necesita el enlace del PR.

## Opciones consideradas
- **Llamar a la API con `internal/github`.** Sin otro programa, pero coyote tendría que mantener lo que `gh` ya resuelve (GitHub Enterprise, sesión, cambios de la API) y no es lo que pidió la persona.
- **Usar `gh` y, si falta, decir cómo instalarlo.** Deja a la persona a medio camino.
- **Instalarlo con el gestor de paquetes** (`brew`, `apt`). Cambia el sistema, a veces pide `sudo` y la versión no se controla.
- **Usar el `gh` de la persona y, si falta, una versión fija del release oficial en la carpeta de coyote.** El mismo criterio que gitleaks (ADR-0021).

## Decisión
- **Qué gh.** El del PATH. Si no hay, la copia de coyote: gh 2.89.0 de `github.com/cli/cli`, para macOS y Linux, amd64 y arm64. Se verifica el SHA-256 del archivo y el del binario, y el del binario otra vez antes de cada uso. Vive en la carpeta de estado (`bin/gh-<versión>`): sin `sudo` y sin tocar el PATH. Subir de versión es un cambio de coyote.
- **Quién lo instala.** Si una persona o un servicio corre `coyote pr create` y falta gh, coyote lo instala y lo dice. Un agente no: el comando se detiene y `coyote gh install` pide su propia aprobación, porque quien aprobó un PR no aprobó instalar un programa. Leer (`gh status`, `pr status`) y `--dry-run` nunca instalan.
- **Comandos.**
  - `coyote pr branch <nombre>` crea la rama de trabajo o cambia a ella si ya existe. No acepta ramas protegidas.
  - `coyote pr create` publica la rama con `coyote push`, con todas sus revisiones, y abre el PR. Sin `--title` ni `--body-file`, arma el título y la descripción con los commits y los archivos. El título y la descripción pasan por R15 y R18.
  - `coyote pr status` lee el PR de la rama: estado y revisión.
  - `--json` da número, URL, estado, autor y si se creó o ya existía.
- **Firma opcional.** `--sign "Coyote RAG"` cierra la descripción con ese nombre, la fecha y la hora. R15 prohíbe atribuir el trabajo a una herramienta o un modelo de IA: la firma dice con qué se abrió el PR, solo aparece si alguien la pide y una que nombre a un modelo o a un asistente se rechaza. Los commits no llevan firma: siguen siendo de su autor.
- **Un PR por rama y base.** Repetir `create` devuelve el PR abierto y no toca su título ni su descripción, que una persona pudo editar. Si una persona cerró el PR de esos mismos commits, no abre otro.
- **La credencial** es la de ADR-0008, en el mismo orden, y va a gh por el entorno. `COYOTE_GITHUB_TOKEN` permite que el PR sea de una cuenta propia de coyote: GitHub no deja que el autor de un PR lo apruebe.
- **Aprobar y unir es de una persona, en GitHub.** Coyote no trae comandos para eso.
- **El gate no cambia para lo demás.** `pr status` y `gh status` son lectura libre. `pr branch`, `pr create` y `gh install` piden aprobación.

## Consecuencias
- La rama, el PR y su registro en el ledger salen de un comando, y un servicio lee el resultado.
- Con la cuenta de la persona, el PR es suyo y no puede aprobarlo; coyote lo avisa al abrirlo.
- `git push` sigue usando las credenciales de git (ADR-0002). Un servicio con cuenta propia necesita además `gh auth setup-git` y una identidad de git para sus commits.
- `coyote run` pasa su entorno al agente. Un servicio debe dar `COYOTE_GITHUB_TOKEN` solo al proceso que corre `coyote pr create`.
- La copia de gh envejece hasta la siguiente versión de coyote; quien quiera otra la instala en su PATH.
