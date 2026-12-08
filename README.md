# ru

Go library for the Anexo C of the **Relatório Único**. The Relatório Único
([relatoriounico.pt](https://www.relatoriounico.pt)) is the report every Portuguese employer owes the
State each year. Its Anexo C, the *Relatório Anual da Formação Contínua*, tells the training each worker
had. An employer types it into the State's program, or sends a file its own software made.

`github.com/opengovpt/ru` holds the annex's fields, its checks and that file. It uses only Go's standard
library and never contacts the Relatório Único, so any Go program can import it.

This is an independent project, not made or endorsed by the Relatório Único's operator, the
Direção-Geral de Coordenação e Planeamento (DGCP) of the Ministério do Trabalho, Solidariedade e
Segurança Social, whose schemas carry the name of the Gabinete de Estratégia e Planeamento (GEP).

**Em português:** ver o [resumo](#resumo-em-português) no fim.

## The library

```go
annex := ru.AnexoC{
	Application: ru.Application{Name: "folha-exemplo", Version: "1.0", Company: "Exemplo, Lda."},
	Year: 2025, Entity: 100001, Name: "Exemplo, Lda.", HadWorkers: true, CAE: "62010",
	Trainings: []ru.Training{{Area: "481", Modality: "06", Hours: 2000, Provider: "02", Level: "04"}},
	Workers: []ru.Worker{{Scheme: "1", NISS: "11234567893", Name: "Ana Exemplo Teste", Situation: "01",
		Records: []ru.Record{{Training: 2, Initiative: "01", Schedule: "01", Certificate: "02"}}}},
}
err := ru.Write(&file, annex, nil)
var problems ru.Problems
if errors.As(err, &problems) {
	for _, p := range problems {
		fmt.Println(p.Field, p.Message)
	}
}
// Trainings[0].Hours is 2000: an action lasts 1 to 1760 hours
// Workers[0].NISS is not a worker's NISS, which the scheme 1 asks for: eleven digits, the first 1, the last a check digit
// Workers[0].Records[0].Training is 2, and the annex lists 1: trainings are counted from 1
// Workers[0].Records[0].Periods is required: one or more
```

- **The annex.** `AnexoC` is an employer's year: its `Trainings`, each told once, and its `Workers`,
  each with a `Record` for every training attended. The fields carry the numbers of the form.
- **The file.** `Write` writes the XML file the Relatório Único's launcher submits and its service
  `submitRFC` carries. It checks the annex first, and writes nothing if anything is wrong. `Problems`
  lists every problem at once, each with a field path. `Read` reads a file back, `Write`'s or another
  program's, and `Check` checks an annex without writing it.
- **Checks.** The limits of the Relatório Único's schemas and the rules of its validation workbook: see
  [What the checks follow](#what-the-checks-follow). `ValidNISS` checks a Segurança Social number's
  check digit.
- **Code tables.** Most fields hold a code of a table: the training's area, its modality, the worker's
  pension scheme, and so on. The Relatório Único serves the tables, year by year, through its service
  `getCodes`; its public dossier names them and does not hold their codes, so this repository has none.
  A program that has them passes them as `Tables`, under the names `TableAreas`, `TableModalities` and
  the rest, and each code is then checked against its table. With no tables, a code only has to be
  there, and the Relatório Único is the one to refuse a code it does not know.

## What the checks follow

The library follows the Relatório Único's dossier for **reference year 2025**, from its
[documents page](https://www.relatoriounico.pt/ru/documents.seam): the technical specification (v1.0,
April 2026), the schemas `relatorio-rfc-3.2.14.xsd`, `anexo-rfc-1.2.14.xsd` and
`tipos-comuns-1.3.14.xsd`, and the workbook *Validações Externas RU2025*, sheet *Anexo C*. Each year has
its own dossier, so the library refuses another year.

| Rule of the workbook | What the library checks |
| --- | --- |
| I. Ano de referência: required | `Year` is 2025 |
| I. ID da Entidade | `Entity` is there |
| I. Nome ou designação social: not empty | `Name` has 1 to 70 characters |
| I.1: yes or no, and "no" ends the annex | `HadWorkers`; when false, no `CAE`, `Trainings` or `Workers` |
| I.2 CAE: in Tabela 04 | five digits; in `TableCAE` when given |
| II.2.1 Regime de reforma: in Tabela 11 | there; in `TableSchemes` when given |
| II.2.2 NISS under scheme 1: starts with 1, valid check digit | the same |
| II.2.2 NISS: at most 20 characters | the same |
| II.3 Nome: 3 to 70 characters | the same |
| II.4 Situação: one option, and only 01 goes on to the trainings | there; `Records` for situation 01, and only for it |
| II.4: a worker more than once only with 01, 02 and 03, none twice | the same, a worker being a NISS |
| II.4: 08 stands alone | the same |
| II.5: for each action, fields 6 to 14 all filled | every field of a `Training` and a `Record` is there |
| II.6: one or more periods | the same |
| II.7 to II.9, II.11 to II.14: an option chosen | there; in its table when given |
| II.10 Duração: more than 0, at most 1760 hours | the same |

The schemas' own limits are checked too: lengths, whole numbers, and a code for every field. A test
validates the files `Write` writes against the official schemas with `xmllint`. The schemas state no
licence, so they are not in this repository: download the dossier and run
`RU_XSD=<folder of the schemas> go test ./...`. Every check has a test that fails without it.

What is **not** checked, and why:

- **The employer's NIF, NISS, address and contacts** (part I of the sheet). They are not in the
  annex's file: the Relatório Único keeps them in its Sistema de Unidades Locais, and means to compare
  the name with the one it holds when the file arrives.
- **II.1, the order number.** The file has none: a worker's place in the list is it.
- **II.2.2, a number under another scheme that passes the NISS check digit.** The workbook marks this
  rule as an error and as a warning, with two messages, and does not say which applies when. The library
  lets it through.
- **"Sem conhecimento".** Under initiatives 02 and 03 some fields may answer "Sem conhecimento" (sheet
  *Campos de resposta obrigatória*). In the file every field holds a code either way, so the library
  asks for a code and does not look at which.

Three things are the library's own reading, where the dossier does not say:

- A worker in situation 01 has at least one record. The workbook says only that every other situation
  ends the worker's answer there.
- A record names its training by the training's place in the list, counted from 1. The specification's
  example has one training, numbered 1.
- A name or a code holds no control character, a line break among them.

## Limits

- No file this library wrote has been submitted to the Relatório Único yet.
- Anexo C only. The Relatório Único has six other annexes.
- There is no service yet. The Relatório Único offers web services to read an employer's data and
  code tables and to submit an annex; a program for them, as
  [sigod](https://github.com/opengovpt/sigo) is for SIGO, is the next step.

## Resumo em português

Biblioteca de código aberto, em Go, para o Anexo C (Relatório Anual da Formação Contínua) do Relatório
Único.

- **O anexo.** `AnexoC` descreve o ano de uma entidade empregadora: as ações de formação, cada uma
  descrita uma vez, e os trabalhadores, com um registo por cada ação frequentada.
- **O ficheiro.** `Write` escreve o ficheiro XML que o launcher do Relatório Único submete e que o
  serviço `submitRFC` transporta. Valida antes o anexo contra os esquemas e as regras de validação do
  próprio Relatório Único, e não escreve nada se houver um erro. Diz todos os erros de uma vez. `Read`
  lê um ficheiro de volta.
- **As tabelas de códigos.** O Relatório Único fornece-as pelo serviço `getCodes`; o dossiê público
  não traz os códigos, por isso este repositório também não. Quem as tiver passa-as como `Tables`, e
  cada código é então validado na sua tabela.
- **O que segue.** O dossiê do ano de referência de 2025: especificações técnicas v1.0, os esquemas
  XSD e o livro *Validações Externas RU2025*. Ainda nenhum ficheiro escrito por esta biblioteca foi
  submetido ao Relatório Único.

Não usa nada além da biblioteca padrão do Go e não contacta o Relatório Único.

Projeto independente, sem ligação à Direção-Geral de Coordenação e Planeamento (DGCP), que opera o
Relatório Único.

## Licence

Apache License 2.0. See [LICENSE](LICENSE).
