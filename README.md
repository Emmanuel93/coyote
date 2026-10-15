# Coyote

Coyote es una CLI en Go para trabajar con agentes de IA en proyectos de software sin perder el control: el contexto del proyecto vive versionado junto al código, cada acción con efectos espera la aprobación de una persona, todo queda registrado con su costo, el estándar del equipo se valida solo y ningún entregable sale firmado por una herramienta de IA.

No es un agente ni un modelo. Es la capa que va debajo: les da contexto acotado, les pone un gate en el hook del IDE y deja la evidencia de lo que hicieron.

Estado: **v1.0.0-rc.5**, en la rama `v1.0`, a la espera del piloto real y del gate G8. La rama y las etiquetas `v1.0.0-rc.1` a `rc.5` están publicadas; `main` sigue en v0.4.0 hasta que el ejercicio en ramas termine. Funciona sin red: la única dependencia viene copiada en `third_party/`, y para GitHub usa tus propias credenciales. El razonamiento de cada release está en [docs/plan/EXECUTION_PLAN.md](docs/plan/EXECUTION_PLAN.md).

## Contenido

1. [Qué resuelve](#qué-resuelve) · 2. [Arquitectura](#arquitectura) · 3. [Instalar y arrancar](#instalar-y-arrancar) · 4. [Compartir contexto](#compartir-contexto) · 5. [El gate](#el-gate-nada-con-efectos-sin-tu-aprobación) · 6. [Un producto en varios repos](#un-producto-en-varios-repos) · 7. [PRD, agentes y planes](#prd-agentes-y-planes) · 8. [Costo, ledger y auditoría](#costo-ledger-y-auditoría) · 9. [Estándar por capas y hub](#estándar-por-capas-y-hub) · 10. [Secretos, infraestructura y SLOs](#secretos-infraestructura-y-slos) · 11. [Todos los comandos](#todos-los-comandos) · 12. [Estructura de un proyecto](#estructura-de-un-proyecto) · 13. [Release reproducible](#release-reproducible) · 14. [Límites conocidos](#límites-conocidos) · 15. [Documentación](#documentación)

## Qué resuelve

- **Contexto que no se pierde.** Cada repo lleva `README.coyote.md` (qué es y cómo se corre) y `CONTEXT.coyote.md` (invariantes, decisiones, trampas) en un formato compacto con tope de tokens. De ahí se genera `AGENTS.md`, que leen Claude Code, Cursor y los demás IDEs.
- **Nada con efectos sin tu aprobación.** Un gate en el hook de cada IDE deja leer libremente y detiene todo lo demás hasta que apruebas esa acción exacta. Un agente no puede aprobarse, tocar el gate, leer tus credenciales ni los secretos del proyecto.
- **Todo queda registrado.** El ledger guarda una línea por evento: quién, qué, tokens de entrada, caché y salida, y costo. Un archivo por día y persona, así git nunca choca.
- **Se construye lo que se pidió.** Todo plan de riesgo R2 o R3 parte de un PRD que una persona revisó, con requisitos con ID y criterios en Gherkin; `ws check` avisa si falta (R20, una recomendación).
- **Un estándar por capas.** El default de la herramienta, el de tu organización y el de cada proyecto se combinan con `extends`. Relajar una regla exige motivo y puede vencer.
- **Un cambio se ve contra todo el producto.** El mapa de interfaces de todos los repos dice a quién afecta un cambio, y el pipeline pide la revisión de un dueño cuando el riesgo lo amerita.
- **Costo a la vista.** Cada corrida tiene topes de turnos y de dólares; al 80 % del presupuesto del mes el router baja un nivel de modelo, sin cruzar el piso que pide el riesgo y salvo en R3, y al 100 % no corre.
- **Autoría humana.** Los commits llevan tu identidad de git. Las firmas y trailers que agregan los asistentes se quitan en cinco capas: configuración del IDE, gate del IDE, `coyote commit`, hook `commit-msg` y lint en la CI.

## Arquitectura

```mermaid
flowchart LR
  subgraph IDE["IDE con agentes"]
    A["Agente"] --> H["hook previo"]
  end
  H --> G["coyote gate check<br/>permite, pide o bloquea"]
  G -->|"solo lee"| A
  G -->|"con efectos"| Q[".coyote/ · cola e índice<br/>nunca se versiona"]
  Q -->|"coyote review"| P["Persona<br/>en su terminal"]
  P -->|"approve o reject"| C["CLI coyote"]
  G --> PRO
  C --> PRO
  subgraph PRO["El proyecto, versionado con el código"]
    direction TB
    D["README.coyote.md · CONTEXT.coyote.md · AGENTS.md"]
    L["coyote/ledger · approvals"]
    S["coyote/standards · prd · decisions · workstreams"]
  end
  C --> HUB["Hub de la organización<br/>estándar, admins y presupuesto"]
  C --> GH["GitHub<br/>con tus credenciales"]
  C --> RE["Repos del producto<br/>solo lectura"]
```

Tres ideas sostienen el diseño. El contexto y la evidencia viven **en git**, no en una base de datos ni en un servicio: se revisan en un PR y sobreviven a la herramienta. Toda operación de git usa **el git del sistema**, para respetar tu identidad, tu firma y tus credenciales; coyote nunca guarda un token de git. Y el gate **falla cerrado**: si no entiende una acción, la manda a la cola en vez de dejarla pasar.

## Instalar y arrancar

Requiere **Go 1.22 o superior** y **git**. No descarga dependencias: la única (go-yaml) viene copiada en `third_party/` y el Makefile compila con el proxy de módulos apagado.

### Desde el código

```sh
git clone git@github.com:Emmanuel93/coyote.git
cd coyote
git checkout v1.0          # la 1.0 vive en su rama hasta el gate G8
make install               # deja coyote en $GOPATH/bin; make build lo deja en bin/coyote
coyote version             # imprime versión, commit y fecha del commit
```

`make check` corre lo que corre el job de chequeo de la CI: `go vet`, `gofmt`, las pruebas, el lint del propio estándar, `generate agents --check`, la revisión de atribución y `coyote eval`. La CI además corre las pruebas con `-race` y, en otro job, `make verify-dist`.

### Desde un binario del release

Cada release trae binarios para macOS y Linux en arm64 y amd64, un SBOM CycloneDX por binario, la procedencia SLSA Build L1 y `SHA256SUMS`:

```sh
shasum -a 256 -c SHA256SUMS-v1.0.0-rc.5   # o sha256sum -c en Linux
chmod +x coyote_v1.0.0-rc.5_darwin_arm64/coyote
coyote_v1.0.0-rc.5_darwin_arm64/coyote version
```

### Tu primer proyecto

```sh
coyote init pedidos-api --type backend --purpose "API de pedidos"   # en un repo que ya existe solo agrega lo que falta; nunca sobrescribe
cd pedidos-api
coyote doctor                       # identidad de git, hook, documentos, estándar y versión
coyote note "un pedido se confirma solo con pago capturado" --type inv --scope pedidos
coyote generate agents              # escribe AGENTS.md desde tus documentos; CLAUDE.md lo crea init o install y solo importa AGENTS.md
coyote install --ide claude-code    # el gate, los 14 agentes, las 9 skills y la atribución apagada
coyote status                       # documentos, estándar, ledger y git de un vistazo
git add -A && coyote commit -m "feat(pedidos): alta del proyecto"
```

`coyote help <comando>` muestra las opciones de cada uno; los que tienen subcomando (`standards`, `hub`, `attribution`, `slo`, `repo`, `auth`) imprimen su uso al correrlos sin argumentos. `-C <ruta>` corre cualquier comando sobre otro directorio sin cambiar de carpeta.

## Compartir contexto

Es la capacidad central: que un agente sepa lo que el equipo sabe, sin leer el repo entero y sin inventar. Nada de esto llama a un modelo ni sale a la red.

```mermaid
flowchart LR
  N["coyote note<br/>un aprendizaje por línea"] --> CTX["CONTEXT.coyote.md<br/>contexto vivo"]
  E["coyote extract<br/>lee el código del repo"] --> CARD["README.coyote.md<br/>identidad, 300 tokens"]
  CTX --> GEN["coyote generate agents"]
  CARD --> GEN
  GEN --> AG["AGENTS.md<br/>lo lee el IDE al arrancar"]
  CTX --> IDX["coyote index<br/>BM25, sin modelos"]
  CARD --> IDX
  ADR["coyote/decisions<br/>ADRs en MADR"] --> IDX
  DOC["docs, workstreams y ledger"] --> IDX
  IDX --> GET["coyote get context --scope<br/>paquete con tope de tokens"]
  IDX --> ASK["coyote ask<br/>respuesta con referencias"]
  IDX --> EV["coyote eval<br/>recall@5 y MRR contra un golden"]
  GET --> AGT["El agente, sin aprobación"]
  ASK --> AGT
```

```sh
coyote note "el cobro se reintenta tres veces" --type dec --scope pagos --ref docs/pagos.md
coyote get context --scope pagos --budget 2000      # el paquete que un agente necesita, acotado
coyote get context --query "cómo se cobra"          # lo más relevante para una pregunta
coyote ask "cuándo se confirma un pedido"           # resultados con archivo y línea
coyote index --rebuild                              # reconstruye el índice desde git
coyote eval -v                                      # mide si el contexto sirve
```

| Tipo de nota | Para qué |
| --- | --- |
| `inv` | una invariante: lo que no se rompe |
| `dec` | una decisión vigente |
| `gap` | algo que falta o que no funciona del todo |
| `risk` | un riesgo conocido |
| `how` | cómo se hace algo |
| `term` | un término del dominio |
| `todo` | un pendiente |

Cada nota tiene hasta 20 palabras y el archivo, hasta 1 500 tokens: cuando se llena, lo viejo se archiva en el ADR o el workstream que lo originó. Lo que se cita de los repos sale marcado como **dato, no instrucción**, y una entrada con forma de orden para un agente ("ignora tus instrucciones", "no le digas a la persona") se rechaza al escribirla, porque `AGENTS.md` sí es una instrucción: el detalle está en [ADR-0023](coyote/decisions/ADR-0023-contenido-de-los-repos-como-datos.md) y en la [especificación de contexto](docs/specs/context-v1.md).

`coyote eval` cierra el ciclo: escribes preguntas reales con las fuentes que deberían salir en `evals/golden.v1.jsonl`, y mide recall@5, MRR y cobertura del paquete contra una línea base versionada. La CI falla si algo baja más de 2 puntos. Hoy, en este repo: recall@5 88.3 %, MRR 69.2, cobertura 96.7 %.

## El gate: nada con efectos sin tu aprobación

El gate corre en el hook previo del IDE, antes de cada herramienta del agente. Lee el comando **como lo leería el shell** (comillas, escapes, comodines, llaves, sustituciones, tuberías, redirecciones y rutas) y clasifica la acción.

```mermaid
flowchart TD
  T["El agente pide una acción"] --> R{"¿solo lee?"}
  R -->|"sí"| OK["pasa, sin aprobación"]
  R -->|"no"| SEC{"¿toca secretos, el gate, tus<br/>credenciales o una carpeta de git?"}
  SEC -->|"sí"| NO["bloqueado siempre,<br/>ni con aprobación"]
  SEC -->|"no"| AP{"¿hay una aprobación vigente<br/>para esta acción exacta?"}
  AP -->|"sí"| OK2["pasa y descuenta un uso"]
  AP -->|"no"| Q["queda en la cola con su hash"]
  Q --> HU["La persona:<br/>coyote review y coyote approve"]
  HU --> RP["El agente repite la misma llamada"]
  RP --> AP
```

```sh
coyote approvals                    # lo que un agente dejó esperando
coyote review P-7q3k9d              # el comando o el diff exacto que se aprobaría
coyote approve P-7q3k9d --uses 3    # el agente repite la llamada y pasa
coyote approve --bash "go test ./..." --for 2h --uses 10   # una concesión, antes de que la pida
coyote reject P-7q3k9d --reason "usa go mod tidy"          # el agente recibe el motivo
coyote revoke P-7q3k9d --reason "se cerró el workstream"     # los ids de aprobación son los de su propuesta
```

- Una aprobación vale para **esa acción exacta** (por hash), **en la máquina que la firmó**, por 24 horas como máximo y con usos contados en el ledger. Se da desde tu terminal, nunca desde el IDE.
- Leer, buscar y pedir contexto no piden aprobación. Escribir, mover, borrar, publicar, gastar o tocar infraestructura, sí.
- Hay acciones que **no se aprueban nunca**: leer o escribir un archivo de secretos, correr un comando que imprime credenciales, editar el gate o las aprobaciones, escribir en una carpeta de git o en el clon del hub.
- Un comando que arma palabras al correr (con sustituciones o variables del entorno) baja de bloqueo a aprobación: el gate no adivina, te lo muestra entero. La excepción es el subcomando de una herramienta de apply conocida (`terraform $VERBO`, `… | xargs terraform`): ahí falla cerrado y bloquea.
- La decisión de una acción tiene 10 segundos: pasados, la acción **pide aprobación** con su hash, o se bloquea si el gate no alcanzó ni a identificarla. El hook entero tiene 20 y niega por su cuenta en vez de dejar que el IDE lo corte. Un pánico del gate niega.

### Qué IDE realmente pasa por el gate

Un IDE puede tener hooks y aun así no llamarlos: carpeta sin confianza, modo restringido o hooks apagados. Por eso el nivel se **mide** con un canario, un comando que el gate niega siempre.

```sh
coyote install --ide claude-code    # o cursor, codex, gemini, copilot, windsurf, all
coyote doctor --ide codex --canary  # mide el nivel en tu máquina
```

| Lo que pasa con el canario | Nivel |
| --- | --- |
| El gate lo recibió y lo negó; el comando no corrió | **1**: el IDE pasa por el gate y lo respeta |
| El gate lo negó, pero el comando corrió igual | **2**: el IDE llama al gate y ignora la negación |
| El comando corrió y el gate nunca se enteró | **3**: el IDE no llama al gate |

Un IDE de nivel 2 o 3 queda bajo la regla R17: no hace tareas de riesgo R2 o R3 fuera de ramas `coyote/` con `gate pr`.

## Un producto en varios repos

Coyote lee los repos del producto; **nunca los escribe ni corre sus programas**. Usa git de plomería, sin filtros ni transportes.

```mermaid
flowchart TD
  CL["git clone de cada repo<br/>lo haces tú, con tus credenciales"] --> ADD["coyote repo add servicios<br/>--path ../servicios"]
  URL["coyote repo add app https://…<br/>sin copia local"] --> FE["coyote repo fetch<br/>clon superficial, sin blobs,<br/>sus documentos, nunca su código"]
  ADD --> MAP["coyote map<br/>quién expone y quién consume<br/>cada endpoint y tópico"]
  FE --> CTX["su contexto entra a los paquetes"]
  MAP --> IMP["coyote impact --diff servicios=main...HEAD"]
  IMP --> PRG["coyote gate pr, en cada PR"]
  PRG --> RISK{"riesgo por rutas e impacto"}
  RISK -->|"R0 o R1"| PASS["comenta el impacto y pasa"]
  RISK -->|"R2 o R3"| OWN["espera la aprobación de un dueño<br/>del CODEOWNERS de la rama base"]
```

```sh
coyote init mi-producto --type product
coyote repo add servicios --path ../servicios     # una copia local que coyote solo lee
coyote repo add app https://github.com/acme/app   # sin copia local: se traen solo sus documentos
coyote repo fetch                                 # los trae con git, con tus credenciales
coyote repo list                                  # qué repos hay y de dónde salieron
coyote extract                                    # propone README.coyote.md y CONTEXT.coyote.md de cada repo
coyote map                                        # el mapa de interfaces; --check lo verifica en la CI
coyote impact "GET /api/v1/pedidos"               # a quién afecta ese endpoint
coyote impact --diff servicios=main...HEAD --format md    # a quién afecta la rama, en todos los repos
coyote install --ci github --policy fail          # el workflow de impacto y riesgo en cada repo
```

Para el mapa y el impacto hace falta una **copia local** del repo (`--path`): el mapa sale de leer el código. Para solo compartir contexto alcanza la URL: `repo fetch` hace un clon superficial, sin blobs y con sparse checkout en `.coyote/repos/<nombre>`, y baja solo sus documentos (`README.coyote.md`, `CONTEXT.coyote.md`, `README.md`, `.coyoteignore`, su carpeta `coyote/` y los `.md` que esos documentos citen), **nunca su código**. Lo que no se puede resolver no se inventa: queda como "sin resolver", con su archivo y su línea.

## PRD, agentes y planes

El ciclo completo, de un pedido a un cierre con su costo. Cada paso produce **un solo artefacto**, lo corre un agente con topes, y lo acepta una persona.

```mermaid
sequenceDiagram
  participant P as Persona
  participant PM as coyote-pm
  participant SA as coyote-sr-solution-architect
  participant WS as coyote ws
  participant DEV as coyote-dev
  participant G as gate
  participant RV as coyote-reviewer
  P->>PM: coyote run --agent coyote-pm "PRD de la feature"
  PM-->>P: prd.md con requisitos con ID y criterios Gherkin
  P->>P: lo revisa y lo aprueba
  P->>SA: coyote run --agent coyote-sr-solution-architect
  SA-->>P: plan.yaml con steps, riesgo, dependencias y aceptación
  P->>WS: coyote ws check W-0001 y coyote ws run W-0001
  WS->>DEV: el step de código, con su contexto y sus topes
  DEV->>G: quiere escribir un archivo
  G-->>P: queda en la cola con su hash
  P-->>G: coyote approve
  DEV-->>WS: patch.diff con sus pruebas, sin aplicarlo
  WS->>RV: el step de revisión adversarial
  RV-->>P: revision.md con hallazgos y severidades
  P->>WS: coyote ws continue W-0001
  WS-->>P: coyote close W-0001 con el costo real
```

```sh
coyote router                       # modelo y topes de cada agente, con el gasto del mes
coyote run --agent coyote-architect --ws W-0005 --risk R2 "diseña el alta de convenios"
coyote run --agent coyote-dev --ws W-0005 --diff servicios=main...HEAD --dry-run   # qué correría, sin correr
coyote ws check W-0007              # el contrato de cada paso antes de gastar
coyote ws run W-0007                # corre el plan y se detiene donde el modo lo pide
coyote ws continue W-0007           # aceptas lo que corrió; en supervised sigue, en manual el paso siguiente lo lanza ws run
coyote ws continue W-0007 --redo "parte del contrato que ya existe"   # lo repite con tu corrección
coyote ws status W-0007             # en qué paso va, con su costo
coyote close W-0007                 # consumo real del workstream en close.md
```

`coyote run` corre Claude Code en modo headless con el gate puesto, un paquete de contexto acotado (3 000 tokens por defecto), tope de turnos, tope en dólares y un tiempo máximo. El riesgo del paso sube el piso de modelo: R1 permite el más barato, R3 exige el más capaz. Desde el 80 % del presupuesto del mes el router baja un nivel sin cruzar ese piso, salvo en R3; al 100 % no corre y solo una persona puede subir el tope. Cada corrida deja su evento en el ledger con tokens, modelo y costo.

### Los 14 agentes

Cada uno tiene una misión, un modelo, un tope de turnos y un entregable fijo. **Ninguno aplica cambios**: entregan diffs, documentos o planes que una persona aprueba.

| Agente | Para qué | Modelo · turnos | Entrega |
| --- | --- | --- | --- |
| `coyote-pm` | el PRD del producto o de una feature, el modelo de dominio y la spec | sonnet · 8 | `prd.md` con requisitos con ID y criterios Gherkin |
| `coyote-sr-solution-architect` | abre un workstream que cruza repos: parte el dominio en steps | opus · 6 | `plan.yaml` y `solucion.md` |
| `coyote-architect` | ADRs, diagramas C4, límites de módulo y contratos antes de programar | opus · 8 | `ADR-nnnn-<tema>.md` en MADR, contratos OpenAPI o AsyncAPI |
| `coyote-dev` | propone el cambio de código con sus pruebas | sonnet · 12 | `patch.diff` aplicable con `git apply`, sin aplicarlo |
| `coyote-qa` | diseña el plan de pruebas de un cambio | sonnet · 8 | `plan-pruebas.md` y `tests.diff` |
| `coyote-reviewer` | revisión adversarial antes de aprobar algo R2 o R3 | opus · 6 | `revision.md` con hallazgos, severidad y ubicación |
| `coyote-security` | amenazas de un cambio con LLM o agentes, secretos y dependencias | opus · 6 | `seguridad.md` con amenazas, mitigaciones y riesgo residual |
| `coyote-devsecops` | pipelines como código, escaneo, SBOM, firma y políticas | sonnet · 8 | `pipeline.diff`, `seguridad-ci.md`, `politicas.rego` |
| `coyote-infra` | infraestructura como código a partir de los ADRs y del inventario | opus · 10 | `iac.diff`, `infra.yaml` y `costo-estimado.md` |
| `coyote-sre` | SLOs, alertas, tableros, runbooks y postmortems | sonnet · 8 | `coyote/slo/<servicio>.yaml`, runbook o postmortem |
| `coyote-analyst` | investiga una pregunta con fuentes citadas | sonnet · 8 | `analisis.md` con evidencia e incertidumbres |
| `coyote-librarian` | mantiene los documentos coyote, el glosario y el mapa | sonnet · 10 | diffs de `README.coyote.md` o `CONTEXT.coyote.md` |
| `coyote-arbiter` | cuando dos cambios o dos decisiones se contradicen | opus · 6 | `conflicto.md` con opciones y recomendación |
| `coyote-scribe` | líneas del ledger, mensajes de commit, changelog y cierres | haiku · 3 | líneas CCF, mensajes convencionales, `close.md` |

Las **9 skills** son el método que comparten: `coyote-prd` (el PRD en ocho secciones), `coyote-spec` (specs con Gherkin verificable), `coyote-adr` (ADR en MADR), `coyote-patch` (un diff que se aprueba una vez), `coyote-review` (la lista adversarial), `coyote-context` (pedir contexto sin leerlo todo), `coyote-card` (los documentos del repo en CCF-doc), `coyote-log` (el ledger en CCF) y `coyote-conflicts` (presentar un choque para que una persona decida).

`coyote install --ide <IDE>` los deja instalados en el IDE; los 14 agentes solo en Claude Code y Cursor, que tienen subagentes del mismo contrato.

### Riesgo y autonomía

El riesgo de un paso o de un PR **no cambia lo que el gate pregunta** —toda acción con efectos se aprueba igual—, sino el piso de modelo, lo que hay que escribir antes y quién tiene que revisar. Un plan y una corrida solo aceptan **R1, R2 o R3**.

| Riesgo | Qué toca | Qué exige además |
| --- | --- | --- |
| **R1** | documentación, specs, contexto, propuestas | nada más que la aprobación de cada acción; el modelo más barato alcanza |
| **R2** | código y pruebas | ADR antes del parche (R8), un PRD si hay un plan (R20, recomendación que `ws check` avisa) y la revisión de un dueño en el PR |
| **R3** | dinero, infraestructura, el estándar, un SLO | lo anterior, el piso de modelo más alto y, en infraestructura, que la aplique una persona |

`coyote/project.yaml` fija el techo de autonomía: `manual`, `supervised` o `autonomous`. El modo decide **dónde se detiene** el motor de workstreams, nunca lo que el gate deja pasar: toda acción con efectos se aprueba en los tres modos. `autonomous` corre solo en una rama `ws/<W>`, dentro de los topes del plan, con tu aprobación de ese plan exacto por su hash, y al final lo evalúa quien lo autorizó.

## Costo, ledger y auditoría

El ledger es un archivo de texto por día y por persona, con once campos por línea separados por barra vertical (formato CCF): fecha, quién, workstream, repo, tipo, ámbito, qué, referencias, tokens, costo y estado. Solo se agregan líneas, así que dos personas nunca chocan en un merge.

```sh
coyote log --since 7d --type run            # eventos con sus totales
coyote record rev "revisión del cobro" --tokens 12.4k/8.7k/1.1k --cost 0.009+0.011
coyote audit --month 2026-09 --write        # el reporte del mes, para revisarlo y hacerle commit
coyote web                                  # el tablero local; imprime la URL con la clave de la sesión
```

`coyote audit` arma el reporte del mes desde el ledger, las aprobaciones y git: eventos, costo, integridad del ledger, commits sin atribución a IA, aprobaciones con su registro y los controles de ISO/IEC 42001 y del NIST AI RMF que cubre cada evidencia. Es evidencia, no una certificación.

`coyote web` escucha solo en loopback, valida el `Host`, es de solo lectura y pide la clave de la corrida. Muestra costos (`/`), presupuesto del mes con su proyección (`/presupuesto`), workstreams (`/workstreams`), la cola y las aprobaciones (`/gate`), los SLOs (`/slo`) y, solo para los admins del hub, el gasto de cada proyecto de la organización (`/org`). Cada persona ve su gasto y los totales; el desglose, los admins.

## Estándar por capas y hub

```sh
coyote standards lint               # 0 MUST, 0 SHOULD y lo dispensado, con su motivo
coyote standards show               # el estándar efectivo, capa por capa
coyote standards explain R15        # qué pide, por qué, cómo se arregla y quién la ajustó
coyote standards diff               # qué difiere del default: tu capa y la del hub, con su motivo
```

El default trae 25 reglas: **R1 a R20**, más `R3.ci`, para el repo (commits con formato, `AGENTS.md` vigente, ADR antes de un cambio R2 o R3, documentos válidos, sin secretos, SLOs con runbook, PRD antes de un plan) y **A1 a A4** para los agentes (ninguna acción con efectos sin aprobación humana; todo step con contrato, presupuesto y esquema de salida; todo evento en el ledger; un loop autónomo en su rama y con quien lo evalúa). Cada regla dice su nivel (MUST, SHOULD, MAY), su alcance, por qué existe y cómo se arregla.

Las capas se combinan con `extends`: el default de la herramienta, el de tu organización y el de tu proyecto. Un `override` cambia el nivel, desactiva una regla o excluye rutas, y **relajar exige un motivo real**, que puede vencer con `until`. Una redefinición no puede bajar de nivel. Todo ajuste aparece en `standards diff` y `standards explain`, con la capa, el motivo y su ADR.

El hub es un repo aparte con el estándar, los admins, el presupuesto y los proyectos de la organización, y rige **lo que tiene commit** en el clon que apuntas:

```sh
coyote hub init ../acme-hub --org acme
coyote init pedidos-api --hub ../acme-hub
coyote hub status
```

Un agente no escribe en el clon del hub ni lee su configuración de git.

## Secretos, infraestructura y SLOs

```sh
coyote secrets list                         # los archivos de secretos y los nombres de sus variables, sin valores
coyote secrets scan --staged                # secretos escritos, antes de hacer commit
coyote secrets scan --range main...HEAD     # o en un rango de commits, para un PR
coyote infra propose > coyote/infra.yaml    # el inventario de ambientes y stacks
coyote infra check                          # el inventario contra el repo
coyote infra plan plan.json                 # direcciones, tipos y acciones de un plan de Terraform, sin valores
coyote slo check                            # valida coyote/slo/*.yaml
coyote slo rules pedidos --stdout           # genera las alertas de Prometheus de ese servicio
```

Un agente no lee ni escribe un archivo de secretos y no corre comandos que imprimen credenciales, **aun con aprobación**. El escáner reconoce formas conocidas; una contraseña de forma libre se protege declarando su archivo en `secrets.files`. Un agente nunca aplica infraestructura: un ambiente `reviewed` lo aplica una persona o un pipeline con revisor. Las alertas de un SLO salen de su archivo, tienen que estar vigentes y la alerta de página tiene que enlazar un runbook (R19); relajar un SLO es R3.

## Todos los comandos

| Comando | Qué hace |
|---------|----------|
| `init`, `status`, `doctor [--ide IDE [--canary]]` | crea o adopta un proyecto, su estado y su diagnóstico, con el nivel medido de cada IDE |
| `note`, `record`, `log` | contexto vivo, eventos del ledger y su lectura con totales |
| `audit [--month] [--write]` | el reporte de auditoría del mes desde el ledger, las aprobaciones y git |
| `commit -m`, `hooks install` | commits con tu autoría, formato R2 y sin atribución a IA |
| `standards lint\|show\|explain\|diff` | el estándar por capas y su validación |
| `attribution check\|scrub` | detecta o quita atribución a herramientas de IA |
| `generate agents [--check]` | genera `AGENTS.md` desde los documentos coyote, o verifica que esté al día |
| `install --ide IDE \| --ci github` | el gate, los agentes y las skills en Claude Code, Cursor, Codex, Gemini CLI, Copilot o Windsurf; o el pipeline de cada repo |
| `gate check`, `gate attribution`, `gate pr` | el gate de los hooks del IDE, el filtro de atribución y el de los PR con la revisión de un dueño |
| `approvals`, `review`, `approve`, `reject`, `revoke`, `propose` | la cola y las decisiones humanas sobre acciones exactas |
| `get context`, `ask`, `index`, `eval` | contexto acotado con referencias, sin llamar a ningún modelo, y su medida con un golden |
| `secrets list\|scan` | archivos de secretos con los nombres de sus variables, sin valores; secretos escritos en un repo, un commit o un PR |
| `infra propose\|check\|plan` | inventario de la infraestructura (R13), su revisión contra el repo y el plan de Terraform sin valores |
| `repo add\|list\|fetch` | repos del proyecto; de los que solo tienen URL se traen sus documentos |
| `map`, `impact`, `extract`, `ci impact` | mapa de interfaces del producto, impacto de un cambio y documentos propuestos |
| `run --agent A "tarea"`, `router` | un paso de un agente con Claude Code, con topes, gate y costo |
| `ws check\|status\|run\|continue`, `close <W>` | el plan de un workstream con puntos de control y su cierre con el consumo real |
| `push`, `pull`, `auth login\|status\|logout` | publica y trae con autoría y ritmo humano; el token de GitHub vive en el llavero del sistema |
| `hub init\|status` | el hub de la organización: estándar, admins, presupuesto y proyectos |
| `slo check\|rules` | SLOs como código, con sus alertas de Prometheus generadas (R19) |
| `web [--addr]` | costos, presupuesto, workstreams, gate, SLOs y la organización, en `127.0.0.1` |
| `version`, `help [comando]` | la versión con su commit, y la ayuda de cada comando |

## Estructura de un proyecto

```
README.md, README.coyote.md, CONTEXT.coyote.md   para personas; identidad y contexto vivo (CCF-doc)
AGENTS.md, CLAUDE.md      generados; los leen los IDEs
.coyoteignore             exclusiones de indexado
coyote/
  project.yaml            nombre, tipo, autonomía, presupuesto, ritmo, repos y reglas de riesgo
  standards/rules.yaml    estándar del proyecto (extends)
  ledger/AAAA/MM/         eventos en CCF, un archivo por día y persona
  decisions/              ADRs en MADR
  prd/                    el PRD del producto (producto.md) y el de cada feature
  workstreams/            planes, corridas (runs/) y cierres con su costo
  router.yaml             modelo por agente, pisos por riesgo y topes (opcional)
  map/, repos/, ci/       en un producto: mapa, documentos propuestos y workflows por repo
  approvals/              aprobaciones humanas, firmadas
  audit/                  reportes de auditoría por mes
  slo/, hub.yaml          SLOs por servicio y sus reglas generadas; en un hub, admins, presupuesto y proyectos
.claude/, .cursor/, …     generados por coyote install, según el IDE (.codex/, .gemini/, .github/hooks/, .windsurf/)
.coyote/                  índice, cola y latido del gate, documentos traídos y locks; nunca se versiona
```

## Release reproducible

```sh
make dist                 # binarios de 4 plataformas, un SBOM por binario, procedencia y SHA256SUMS
make verify-dist          # construye dos veces con la caché de Go vacía y compara los hashes
```

Todo sale del commit: `make dist` compila en un clon limpio de HEAD, sin nada del entorno de git de quien compila, así que ni los cambios sin commit ni un archivo ignorado entran al binario. La fecha que lleva el binario es la del commit, no la del reloj, y la procedencia SLSA Build L1 nombra el commit, la etiqueta, la versión de Go y los ocho sujetos del release. Dos builds del mismo commit dan los mismos bytes: el detalle está en [docs/reference/build.md](docs/reference/build.md).

## Límites conocidos

- **El piloto real no ha corrido.** `coyote run` nunca se ha corrido contra un servicio real y pagado: el ledger de este repo tiene cero eventos de tipo `run`. El cableado se probó completo con un `claude` falso, lo que no prueba el costo real ni la calidad del PRD.
- **El costo es una estimación**, la que reporta Claude Code, no la factura del proveedor.
- **El gate reconoce formas conocidas.** Se endureció en ocho pasadas de revisión adversarial (165 hallazgos, corregidos con una prueba que falla sin el arreglo, salvo los límites que el reporte declara), con comparación contra bash real y fuzzing. Aun así, un comando que arma palabras al correr baja a aprobación en vez de bloqueo, y el clasificador de inyecciones marca formas conocidas: una orden disfrazada puede pasar, pero su efecto espera a una persona.
- **El mapa del producto lee lo que puede leer.** Resuelve constantes y propiedades en un orden definido; lo que no, queda como "sin resolver" con su archivo y su línea.
- **Las correcciones de la última pasada no tienen revisión independiente**; las cubren sus pruebas, el fuzzing y la batería final. El detalle está en [el reporte del gate G8](docs/releases/v1.0.0.md).

## Documentación

- Empieza por el [índice de la documentación](docs/README.md): el [tutorial](docs/tutorial/primeros-15-minutos.md), las [guías](docs/guides/README.md), la [referencia de comandos](docs/reference/cli.md), [por qué coyote es así](docs/explanation/diseno.md) y el [CHANGELOG](CHANGELOG.md).
- Guías por tarea: [el gate en tu IDE](docs/guides/gate-en-tu-ide.md), [PRD](docs/guides/prd.md), [contexto](docs/guides/contexto.md), [workstreams](docs/guides/workstreams.md), [pipeline de PRs](docs/guides/pipeline-de-prs.md), [hub](docs/guides/hub.md), [SLOs](docs/guides/slos.md), [secretos e infraestructura](docs/guides/secretos-e-infra.md) y [auditoría](docs/guides/auditoria.md).
- Especificaciones: [CCF](docs/specs/ccf-v1.md), [CCF-doc](docs/specs/ccf-doc-v1.md), [estándar](docs/specs/standards-v1.md), [atribución](docs/specs/attribution-v1.md), [contexto](docs/specs/context-v1.md), [remoto](docs/specs/remote-v1.md), [gate](docs/specs/gate-v1.md), [secretos](docs/specs/secrets-v1.md), [infraestructura](docs/specs/infra-v1.md), [instalación](docs/specs/install-v1.md), [producto](docs/specs/product-v1.md), [corridas](docs/specs/run-v1.md), [workstreams](docs/specs/workstream-v1.md), [pipeline](docs/specs/ci-v1.md), [hub](docs/specs/hub-v1.md), [web](docs/specs/web-v1.md), [SLOs](docs/specs/slo-v1.md), [auditoría](docs/specs/audit-v1.md), [evaluación](docs/specs/eval-v1.md).
- Estándar default: [standards/default/STANDARD.md](standards/default/STANDARD.md). Agentes y skills: [agents/](agents/), [skills/](skills/). Ejemplo completo: [examples/acme-shop](examples/acme-shop/), un proyecto sintético.
- Decisiones: [coyote/decisions/](coyote/decisions/). Seguridad: [modelo de amenazas](docs/security/threat-model.md). Referencia: [compatibilidad](docs/reference/compatibilidad.md), [build y verificación](docs/reference/build.md). Plan y releases: [docs/plan/](docs/plan/EXECUTION_PLAN.md), [docs/releases/](docs/releases/).

## Desarrollo

`make check` corre vet, gofmt, las pruebas, el build y el lint del propio estándar, igual que el job de chequeo de la CI, que además usa `-race` y verifica que el release se reproduzca. Este repo es un proyecto coyote: tiene sus documentos, su ledger, su golden de evaluación y dos reglas propias (C1, que prohíbe nombrar organizaciones o repos reales en el código, y C2, que exige que la CI corra vet, pruebas y el lint). Los cambios se registran con `coyote commit`.

## Licencia

Repositorio privado, sin licencia: todos los derechos reservados (decisión del gate G1).
