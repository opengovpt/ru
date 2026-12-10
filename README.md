# ru

Go library for the Anexo C of the **Relatório Único**. The Relatório Único
([relatoriounico.pt](https://www.relatoriounico.pt)) is the report every Portuguese employer owes the
State each year. Its Anexo C, the *Relatório Anual da Formação Contínua*, tells the training each worker
had. An employer types it into the State's program, or sends a file its own software made.

`github.com/opengovpt/ru` holds the annex's fields, its checks, its code tables and that file. It uses
only Go's standard library and never contacts the Relatório Único, so any Go program can import it.

This is an independent project, not made or endorsed by the Relatório Único's operator, the
Direção-Geral de Coordenação e Planeamento (DGCP) of the Ministério do Trabalho, Solidariedade e
Segurança Social, whose schemas carry the name of the Gabinete de Estratégia e Planeamento (GEP).

**Em português:** ver o [resumo](#resumo-em-português) no fim.

## The library

```go
annex := ru.AnexoC{
	Application: ru.Application{Name: "folha-exemplo", Version: "1.0", Company: "Exemplo, Lda."},
	Year: 2025, Entity: 100001, Name: "Exemplo, Lda.", HadWorkers: true,
	CAE:       "62010", // of the CAE Rev.3: the Rev.4 calls it 62100
	Trainings: []ru.Training{{Area: "481", Modality: "08", Hours: 2000, Provider: "07", Level: "04"}},
	Workers: []ru.Worker{{Scheme: "1", NISS: "11234567893", Name: "Ana Exemplo Teste", Situation: "01",
		Records: []ru.Record{{Training: 1, Initiative: "01", Schedule: "01", Certificate: "03"}}}},
}
err := ru.Write(&file, annex)
var problems ru.Problems
if errors.As(err, &problems) {
	for _, p := range problems {
		fmt.Println(p.Field, p.Message)
	}
}
// CAE is not in the table RU_CAE_5DIG
// Trainings[0].Hours is 2000: an action lasts 1 to 1760 hours
// Workers[0].NISS is not a worker's NISS, which the scheme 1 asks for: eleven digits, the first 1, the last a check digit
// Workers[0].Records[0].Periods is required: one or more
```

- **The annex.** `AnexoC` is an employer's year: its `Trainings`, each told once, and its `Workers`,
  each with a `Record` for every training attended. The fields carry the numbers of the form.
- **The file.** `Write` writes the XML file the Relatório Único's launcher submits and its service
  `submitRFC` carries. It checks the annex first, and writes nothing if anything is wrong. `Problems`
  lists every problem at once, each with a field path. `Read` reads a file back, `Write`'s or another
  program's, and `Check` checks an annex without writing it.
- **Checks.** The limits of the Relatório Único's schemas, the rules of its validation workbook, and
  three rules its test service applies: see [What the checks follow](#what-the-checks-follow).
  `ValidNISS` checks a Segurança Social number's check digit.
- **Code tables.** Most fields hold a code of a table: the training's area, its modality, the worker's
  pension scheme, and so on. The annex's eleven tables are in the library as lists, `ru.Modalities` and
  the rest. Each is a `[]Code`, and `Find` looks a code up. A code that is not in its table is a
  problem. See [The code tables](#the-code-tables).

## What the checks follow

The library follows the Relatório Único's documents for **reference year 2025**, from its
[documents page](https://www.relatoriounico.pt/ru/documents.seam): the technical specification (v1.0,
April 2026), the schemas `relatorio-rfc-3.2.14.xsd`, `anexo-rfc-1.2.14.xsd` and
`tipos-comuns-1.3.14.xsd`, the workbook *Validações Externas RU2025*, sheets *Anexo C* and *Campos de
resposta obrigatória*, and the workbook of codes (version 1.2). Each year has its own documents, so the
library refuses another year.

| Rule of the validation workbook | What the library checks |
| --- | --- |
| I. Ano de referência: required | `Year` is 2025 |
| I. ID da Entidade | `Entity` is there |
| I. Nome ou designação social: not empty | `Name` has 1 to 70 characters |
| I.1: yes or no, and "no" ends the annex | `HadWorkers`; when false, no `CAE`, `Trainings` or `Workers` |
| I.2 CAE: in Tabela 04 | in `CAE` |
| II.2.1 Regime de reforma: in Tabela 11 | in `Schemes` |
| II.2.2 NISS under scheme 1: starts with 1, valid check digit | the same |
| II.2.2 NISS: at most 20 characters | the same |
| II.3 Nome: 3 to 70 characters | the same |
| II.4 Situação: one option, and only 01 goes on to the trainings | in `Situations`; `Records` for situation 01, and only for it |
| II.4: a worker more than once only with 01, 02 and 03, none twice | the same, a worker being a NISS |
| II.4: 08 stands alone | the same |
| II.5: for each action, fields 6 to 14 all filled | every field of a `Training` and a `Record` is there |
| II.6: one or more periods | one or more, each in `Periods` |
| II.7 to II.9, II.11 to II.14: an option chosen | each in its table |
| II.10 Duração: more than 0, at most 1760 hours | the same |

Three checks follow the Relatório Único's test service (see
[What the test service said](#what-the-test-service-said)): two rules that no document states, and one
the workbook leaves open.

| What the test service answers | What the library checks |
| --- | --- |
| *É necessária a inserção de pelo menos um elemento* (the workers) | an annex that answers yes lists one worker or more |
| *Formação não é utilizada em nenhum registo* | every `Training` is named by a `Record` |
| *Código do Regime de reforma aplicado inválido face ao NISS indicado* | under a scheme other than 1 the number is no NISS, a worker's or a legal person's: `ValidNISS` is false |

The third is the last part of the workbook's rule II.2.2, which the workbook marks both as an error and
as a warning, with a message for each. The test service refuses the file.

The schemas' own limits are checked too: lengths, whole numbers, and a code for every field. A test
validates the files `Write` writes against the official schemas with `xmllint`. The schemas state no
licence, so they are not in this repository: download them and run
`RU_XSD=<folder of the schemas> go test ./...`. Every check has a test that fails without it.

What is **not** checked, and why:

- **The employer's NIF, NISS, address and contacts** (part I of the sheet). They are not in the
  annex's file: the Relatório Único keeps them in its Sistema de Unidades Locais, and means to compare
  the name with the one it holds when the file arrives.
- **II.1, the order number.** The file has none: a worker's place in the list is it.
- **The sheet *Campos de resposta obrigatória*.** It makes fields 7, 8, 12, 13 and 14 compulsory under
  initiative 01, and under initiatives 02 and 03 lets an employer who does not know answer them with
  the code "Sem conhecimento". No table has a code of that name: the five tables of those fields each
  have one named *Desconhecido* or *Desconhecida*, 999 among the areas and 99 in the other four. The
  schemas ask for a code in each field under any initiative, and the test service takes the code for
  unknown under initiative 01 too. So the library asks for a code of the table, and no more.

Three things are the library's own reading, where the documents do not say. The test service was asked
about each:

- A worker in situation 01 has at least one record. The workbook says only that every other situation
  ends the worker's answer there. The test service says the same: *Falta registar o trabalhador em pelo
  menos uma formação*.
- A record names its training by the training's place in the list, counted from 1. The specification's
  example has one training, numbered 1. The test service refuses a record numbered 0, and one numbered 2
  where the annex lists one training: *Registo pertence a formação não existente*.
- A name or a code holds no control character, a line break among them. The test service refused a
  worker's name with a line break in it, under its rule for the name's length. No other field and no
  other such character was tried.

## What the test service said

On 8 December 2026 files this library wrote were sent to the Relatório Único's **test** service: the
operation `submitRFC` under `/webservices_RU2025/test/`, for the test entity the specification prints
and reference year 2025, with made-up workers. There were eighteen submissions, one at a time. Nothing
was sent to the production service.

The test service checked each file, and answered a rule break with the code 1000 and a message for
each field. A file its checks found nothing wrong with got the code 99999, *Erro interno.*: the
plainest file `Write` writes, an annex that answers no, and the plain file again with `force`. So
**the test service stored no file, and no file of this library has been accepted from end to end.**
The test entity has no active establishment for 2025 there, and has one for 2024, which may be why.
Below, "passes" says that the checks found nothing, as with the plain file.

| File | The test service |
| --- | --- |
| The plain annex: one training, one worker, one record | passes, then *Erro interno.* |
| An annex that answers no | passes |
| Two trainings; a worker in situations 01 and 02, one in 08, one under scheme 2 | passes |
| Yes, one worker in situation 02, no training | passes |
| Yes, no worker | refused: *É necessária a inserção de pelo menos um elemento* |
| A training no record names | refused: *Formação não é utilizada em nenhum registo* |
| Situation 01, no record | refused: *Falta registar o trabalhador em pelo menos uma formação* |
| A record numbered 0, or numbered 2 where there is one training | refused: *Registo pertence a formação não existente, deve ser eliminado* |
| The CAE 62010, of the Rev.3 | refused: *Campo com código não existente na tabela* |
| The CAE 6210, of four digits | refused: *CAE da SEDE deve ter cinco dígitos* |
| Scheme 2, a number that is a worker's NISS, or a legal person's | refused: *Código do Regime de reforma aplicado inválido face ao NISS indicado* |
| Scheme 2, eleven digits that start with 3 and end in the check digit | passes |
| A worker's name with a line break in it | refused: *Rectifique/complete o nome do trabalhador. (entre 3 a 70 caracteres)* |
| The code for unknown in fields 7, 8, 12, 13 and 14, under initiative 01 | passes |
| 1761 hours, a wrong check digit under scheme 1, an area of no table | refused, each with its own message |

Eight of the seventeen files are as `Write` wrote them, before it had the three rules above. The other
nine are its plain file changed by hand.

## The code tables

The lists are the tables of the workbook the Relatório Único publishes on its
[documents page](https://www.relatoriounico.pt/ru/documents.seam) as *Outras tabelas 2025*, a zip
archive that holds `TABELAS_DE_CODIGOS_RELATORIO UNICO_2025_Versão1.2.xlsx`: version 1.2, reference
year 2025.

| | sha256 |
| --- | --- |
| The archive | `aff2086bf6dd2f9aea4a670e63eacad48f4d04dbef45ba0635dbbf92563ee46c` |
| The workbook in it | `a30e11b307cd7380bf6cdd0082b38904559fafe770e1d89b45a245d2c17235f4` |

| List | Table of the workbook | Its name in the file | Codes |
| --- | --- | --- | ---: |
| `CAE` | 04, Classificação Portuguesa das Atividades Económicas (CAE Rev.4) | `RU_CAE_5DIG` | 915 |
| `Schemes` | 11, Regime de reforma aplicado | `RU_REREAP` | 3 |
| `Situations` | 28, Situação face à frequência de formação profissional ou equivalente | `RU_SITFREQ` | 4 |
| `Periods` | 29, Período de referência da formação | `RU_PEDREF` | 4 |
| `Areas` | 30, Área de educação/formação da ação | `RU_AREAFORM` | 97 |
| `Modalities` | 31, Modalidade de formação | `RU_MODAL` | 9 |
| `Initiatives` | 32, Iniciativa da formação | `RU_INICIAT` | 3 |
| `Schedules` | 33, Horário da formação | `RU_HORFORM` | 3 |
| `Providers` | 34, Entidade formadora | `RU_ENTFORM` | 10 |
| `Certificates` | 35, Tipo de certificado/diploma | `RU_DIPLOM` | 9 |
| `Levels` | 36, Nível de qualificação da formação | `RU_QUALIF` | 10 |

`lists_gen.go` is generated. The workbook states no licence, so it is not in this repository; download
it, and

```sh
go run ./internal/genlists -tables <the workbook> -o lists_gen.go
RU_TABLES=<the workbook> go test ./...   # lists_gen.go is what the workbook gives
```

The generator refuses a workbook whose sheets are not these eleven tables, all of one reference year,
each code once and with a name. The lists are variables: a program that holds a later edition of a
table assigns it, as in `ru.Modalities = newer`, before it checks an annex.

On 8 December 2026 the test service's `getCodes` answered, for 2025, the same eleven tables under the
same names, each with the codes of the workbook. Its `RU_CAE_5DIG` holds 1 025 more: the CAE's levels
of two, three and four digits, which an annex does not take. Ten names are worded differently there:
seven in the spelling of before the 1990 agreement (*Acção*, *Directa*, *Fevereiro*), two that say
more (initiative 02 names its article of the law, certificate 06 says what it does not certify), and
*Outro tipo de entidades* for provider 09. The lists keep the workbook's names.

Where the documents disagree, the library follows the workbook of codes, which is the tables
themselves:

- **Table 04 is the CAE Rev.4**, at its five digits. The schemas' comment and the validation workbook
  still call it CAE Rev.3. A Rev.3 code the Rev.4 dropped, such as 62010, is refused.
- **Table 35 is the certificate and table 36 the level**, as the validation workbook has them. The
  schema's comments give both the number 35.
- **Table 30 is areas of the CNAEF.** The workbook does not name the CNAEF. It sets 97 three-digit
  areas under the CNAEF's three levels, and each is a code of the CNAEF (Portaria n.º 256/2005) as
  [sigo](https://github.com/opengovpt/sigo) holds it. The CNAEF has 19 more, the codes that stand for
  a whole area of study, such as 480: table 30 does not take them.
- **Table 11's code 1 is Segurança social**, the scheme whose number must be a NISS. 2 is the Caixa
  Geral de Aposentações and 8 another scheme.

## Limits

- No file this library wrote has been stored by the Relatório Único. Its test service checked them on
  8 December 2026 and answered each one that passed its checks with an internal error: see
  [What the test service said](#what-the-test-service-said). The production service has never been
  sent one, and may check what the test service does not.
- Of what the library refuses, the test service was asked only about the files of that table. A
  situation twice, situation 08 beside another, and the lengths of names were not tried.
- Question I.1 has two wordings: the schema asks whether the employer had workers in service during
  the year, the validation workbook whether workers attended training. The test service takes a yes
  with one worker who attended nothing and no training, and refuses a yes with no worker. `HadWorkers`
  follows it.
- Reference year 2025 only. Another year needs that year's schemas, rules and tables.
- Anexo C only. The Relatório Único has six other annexes.
- `rud` runs locally (OpenAPI and MCP build/parse/validate/summarize, plus CLI `rud check`
  validation/summary for Anexo C). Submitting directly to the Relatório Único's SOAP web services
  (`submitRFC`, `getCodes`, `getRUData`) is not wired yet.

## `rud` (local browser app, HTTP API, OpenAPI, MCP and CLI)

`rud` (`github.com/opengovpt/ru/rud`) wraps the library as a local browser app (`rud` / `rud app`),
an HTTP API (OpenAPI 3.1 / 3.0.3, 8 MiB request limit), a stateless MCP server (`/mcp` + stdio
`rud mcp`), and a terminal validator (`rud check`, exit codes `0` valid / `1` validation failed / `2`
usage or I/O/parse error).

### On your own computer

Download the file for your computer from the [latest release](https://github.com/opengovpt/ru/releases)
(once published) or build from source (`cd rud && go build .`):

| Computer | File |
| --- | --- |
| Windows (64-bit) | `rud-windows-amd64.exe` |
| Mac (Apple Silicon) | `rud-macos-arm64.tar.gz` |
| Mac (Intel) | `rud-macos-amd64.tar.gz` |
| Linux (64-bit) | `rud-linux-amd64.tar.gz` |

The binaries are not code-signed: Windows SmartScreen asks for confirmation ("More info" -> "Run anyway"),
and macOS Gatekeeper asks you to allow the app in System Settings -> Privacy & Security on the first run.
Verify downloads against `SHA256SUMS`.

Open `rud` (running `rud` with no arguments starts `rud app` and opens your browser; scripts and
containers should pass an explicit subcommand such as `rud check` or `rud serve`):

- It listens **only on this computer** (`127.0.0.1:8080`, or a free local port if busy) and opens a
  local Portuguese page in your browser where you can drag-and-drop Anexo C XML files, see every rule
  violation with its field path, review training hours by CNAEF area, and validate NISS numbers.
- The local page itself runs with strict CSP (`default-src 'none'`) and makes zero external requests
  (if you manually open `/docs`, that OpenAPI viewer loads Stoplight Elements from `unpkg.com`). No
  XML, worker names, or NISS leave your computer.
- `rud app` is meant for your own personal computer (not a shared multi-user host). It writes a
  per-run random bearer token to `rud/app.json` inside your OS user configuration directory
  (`$XDG_CONFIG_HOME/rud/app.json` or `~/.config/rud/app.json` on Linux, `~/Library/Application Support/rud/app.json` on macOS,
  `%AppData%\rud\app.json` on Windows; mode `0600` on Unix) so `rud mcp` discovers it with zero
  tokens or flags — checking an HMAC proof-of-life before sending the token.
- The page includes ready-to-copy snippets under **«Ligar uma IA neste computador»** for Claude Desktop,
  Claude Code, and Codex (each runs `<path-to-rud> mcp`). If building from source, copy snippets from
  a built binary (`go build .`) rather than `go run . app` whose temporary binary path disappears on exit.
- Close the terminal window or click **«Terminar o rud»** to stop cleanly and remove `app.json`.

### Server, OpenAPI, MCP and CLI

Note: until library `v0.1.0` is tagged, `rud/go.mod` uses a local `replace` against `..`, so run it
from a clone of this repository. The interactive `/docs` viewer loads Stoplight Elements from `unpkg.com`.

```sh
cd rud

# Open the local browser app (default when run with no arguments)
go run . app

# Validate and summarize an existing Anexo C XML file (or '-' for stdin)
go run . check ../anexo-c.xml

# Serve HTTP API (OpenAPI) + MCP for multi-user or network hosts (put TLS in front)
export RUD_TOKEN=$(openssl rand -hex 24)
go run . serve --addr 127.0.0.1:8080

# Print OpenAPI 3.1 (or --3.0 for Postman / GPT Actions, with optional --server URL)
go run . openapi --3.0 --server https://ru.example.com

# Relay MCP over stdin/stdout (finds running rud app automatically, or set RUD_TOKEN + --url)
go run . mcp
```

## Resumo em português

Biblioteca de código aberto, em Go, e aplicação local (`rud`) para o Anexo C (Relatório Anual da Formação Contínua) do Relatório Único.

- **No seu computador (`rud`).** Abra `rud` (ou `rud app`) para abrir uma página local no navegador onde pode arrastar um ficheiro XML do Anexo C, ver todos os erros com o caminho do campo, consultar o resumo de horas por área CNAEF, validar NISS e ligar assistentes de IA (Claude Desktop, Claude Code, Codex) via MCP sem configurar tokens. Tudo corre só no seu computador.
- **O anexo.** `AnexoC` descreve o ano de uma entidade empregadora: as ações de formação, cada uma
  descrita uma vez, e os trabalhadores, com um registo por cada ação frequentada.
- **O ficheiro.** `Write` escreve o ficheiro XML que o launcher do Relatório Único submete e que o
  serviço `submitRFC` transporta. Valida antes o anexo contra os esquemas e as regras de validação do
  próprio Relatório Único, e não escreve nada se houver um erro. Diz todos os erros de uma vez. `Read`
  lê um ficheiro de volta.
- **As tabelas de códigos.** As onze tabelas do anexo estão na biblioteca como listas, `ru.Modalities`
  e as restantes, geradas a partir do livro de códigos que o Relatório Único publica (*Outras tabelas
  2025*, versão 1.2). Um código que não esteja na sua tabela é um erro. A tabela 04 é a CAE Rev.4.
- **O que segue.** Os documentos do ano de referência de 2025: especificações técnicas v1.0, os
  esquemas XSD, o livro *Validações Externas RU2025* e o livro de códigos.
- **O serviço de testes.** Em 8 de dezembro de 2026, o serviço de testes do Relatório Único validou
  ficheiros escritos por esta biblioteca, que passou a aplicar três regras como ele as aplica: um anexo
  com resposta "Sim" tem pelo menos um trabalhador, cada formação tem pelo menos um registo, e um
  número que é um NISS só é aceite no regime 1. A todos os ficheiros sem erros o serviço de testes
  respondeu "Erro interno.", pelo que nenhum ficou entregue. Nada foi enviado ao serviço de produção.

A biblioteca não usa nada além da biblioteca padrão do Go e nunca contacta o Relatório Único.

Projeto independente, sem ligação à Direção-Geral de Coordenação e Planeamento (DGCP), que opera o
Relatório Único.

## Licence

Apache License 2.0. See [LICENSE](LICENSE).
