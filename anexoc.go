package ru

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// The namespaces of a report and of its Anexo C, and the structure version (XML_DATA) the schemas fix for each.
const (
	reportNS, reportVersion = "http://www.gep.msess.gov.pt/sguri/ru", "3.2.14"
	annexNS, annexVersion   = "http://www.gep.msess.gov.pt/sguri/ru/anexo_rfc", "1.2.14"
)

// AnexoC is an employer's Anexo C for one year. The comments give each field's number on the form.
type AnexoC struct {
	Application Application // the program that makes the file
	Year        int         // Ano de referência: ReferenceYear
	Entity      int64       // ID da Entidade: the number the Sistema de Unidades Locais gave the employer
	Name        string      // I. Nome ou designação social, up to 70 characters
	// HadWorkers answers question I.1 (exist_trabalhadores). When it is false the annex ends there: it has no
	// CAE, no trainings and no workers. When it is true the annex lists one worker or more.
	HadWorkers bool
	CAE        string     // I.2 Atividade económica principal em 31 de dezembro (TableCAE)
	Trainings  []Training // II. the training actions, each told once, and each named by a record
	Workers    []Worker   // II. the workers: one or more
}

// Application is the program that made a file (header, aplicacao): its name, its version, and who makes it.
// Every file says all three.
type Application struct{ Name, Version, Company string }

// Training is a training action (formação): what is the same for every worker who attended it. Once a worker
// attended it at the employer's initiative, none of its codes is the one for unknown.
type Training struct {
	Area     string // II.7 Área de educação/formação da ação, a code of TableAreas
	Modality string // II.8 Modalidade da formação (TableModalities)
	Hours    int    // II.10 Duração da ação, in hours: 1 to 1760
	Provider string // II.12 Entidade formadora (TableProviders)
	Level    string // II.14 Nível de qualificação da formação (TableLevels)
}

// Worker is a line of II. Trabalhadores: a worker in one situation. A worker has a line for each of the
// situations 01, 02 and 03 that applies, and no situation twice; in any other situation, one line only.
type Worker struct {
	Scheme    string   // II.2.1 Regime de reforma aplicado (TableSchemes): SchemeNISS is Segurança social
	NISS      string   // II.2.2 NISS ou equiparado, up to 20 characters; a worker's NISS under SchemeNISS, no NISS under another
	Name      string   // II.3 Nome, 3 to 70 characters
	Situation string   // II.4 Situação face à frequência de formação profissional (TableSituations)
	Records   []Record // the trainings attended: for SituationAttended, and only for it
}

// Record is one training a worker attended (registo).
type Record struct {
	Training    int      // the action: its number in AnexoC.Trainings, counted from 1
	Initiative  string   // II.9 Iniciativa da formação (TableInitiatives)
	Schedule    string   // II.11 Horário da formação (TableSchedules)
	Certificate string   // II.13 Tipo de certificado/diploma (TableCertificates)
	Periods     []string // II.6 Período de referência da formação (TablePeriods): one or more
}

// Check reports everything wrong with the annex at once, as Problems, or nil. Each code must be in its table.
//
// Each check's comment names its rule: a type of the schemas, or a field of the sheet "Anexo C" of the
// workbook Validações Externas RU2025, by its part and number. Three checks follow the Relatório Único's test
// service, and their comments give its message: two are rules no document states, and the third is one the
// workbook marks both as an error and as a warning.
func (a AnexoC) Check() error {
	var c checker
	c.text("Application.Name", a.Application.Name) // minType, as the next two
	c.text("Application.Version", a.Application.Version)
	c.text("Application.Company", a.Application.Company)
	if a.Year != ReferenceYear { // I, Ano de referência; the schemas are this year's
		c.add("Year", "is %d: this version of the package writes the annex of %d", a.Year, ReferenceYear)
	}
	if a.Entity <= 0 { // I, ID da Entidade
		c.add("Entity", "is required")
	}
	c.length("Name", a.Name, 1, 70) // I, Nome ou designação social; max70Type
	if !a.HadWorkers {              // I.1: "Caso seja Não termina a resposta ao anexo"
		const ends = "is for an annex that answers yes to question I.1 (HadWorkers)"
		if a.CAE != "" {
			c.add("CAE", ends)
		}
		if len(a.Trainings) > 0 {
			c.add("Trainings", ends)
		}
		if len(a.Workers) > 0 {
			c.add("Workers", ends)
		}
		return c.err()
	}
	c.code("CAE", a.CAE, TableCAE, CAE) // I.2
	// The sheet "Campos de resposta obrigatória": fields 7, 8, 12 and 14 are a training's, and compulsory
	// once a record of it is at the employer's initiative. employer is the first such record of each.
	// named are the trainings a record names.
	employer, named := map[int]string{}, map[int]bool{}
	for i, w := range a.Workers {
		for j, r := range w.Records {
			named[r.Training] = true
			if r.Initiative == InitiativeEmployer && employer[r.Training] == "" {
				employer[r.Training] = fmt.Sprintf("Workers[%d].Records[%d]", i, j)
			}
		}
	}
	for i, t := range a.Trainings {
		f, by := fmt.Sprintf("Trainings[%d].", i), employer[i+1]
		if !named[i+1] { // the test service: "Formação não é utilizada em nenhum registo"
			c.add(fmt.Sprintf("Trainings[%d]", i), "is named by no record: the Relatório Único takes a training only with a worker who attended it")
		}
		c.answer(f+"Area", t.Area, TableAreas, Areas, by)                   // II.7
		c.answer(f+"Modality", t.Modality, TableModalities, Modalities, by) // II.8
		if t.Hours < 1 || t.Hours > 1760 {                                  // II.10
			c.add(f+"Hours", "is %d: an action lasts 1 to 1760 hours", t.Hours)
		}
		c.answer(f+"Provider", t.Provider, TableProviders, Providers, by) // II.12
		c.answer(f+"Level", t.Level, TableLevels, Levels, by)             // II.14
	}
	if len(a.Workers) == 0 { // the test service: "É necessária a inserção de pelo menos um elemento"
		c.add("Workers", "is required: an annex that answers yes to question I.1 (HadWorkers) lists one worker or more")
	}
	lines := map[string][]int{} // the lines of each worker, by NISS
	for i, w := range a.Workers {
		if strings.TrimSpace(w.NISS) != "" {
			lines[w.NISS] = append(lines[w.NISS], i)
		}
	}
	for i, w := range a.Workers {
		f := fmt.Sprintf("Workers[%d].", i)
		scheme := c.code(f+"Scheme", w.Scheme, TableSchemes, Schemes) // II.2.1
		// II.2.2: at most 20 characters (nissWorkerType too); under scheme 1, "o 1º digito da esquerda do NISS
		// tem de ser 1 e o check-digito ser válido".
		if c.length(f+"NISS", w.NISS, 1, 20) && w.Scheme == SchemeNISS && !(w.NISS[0] == '1' && ValidNISS(w.NISS)) {
			c.add(f+"NISS", "is not a worker's NISS, which the scheme %s asks for: eleven digits, the first 1, the last a check digit", SchemeNISS)
		}
		// II.2.2, its last part: under another scheme "o NISS não deve validar com check-digito". The test
		// service refuses a worker's NISS and a legal person's there ("Código do Regime de reforma aplicado
		// inválido face ao NISS indicado"), and took eleven digits that start with 3 and end in the check digit.
		if scheme && w.Scheme != SchemeNISS && ValidNISS(w.NISS) {
			c.add(f+"Scheme", "is %s, and the number is a NISS: a Segurança Social number goes under the scheme %s", w.Scheme, SchemeNISS)
		}
		c.length(f+"Name", w.Name, 3, 70) // II.3
		// II.4: a worker has more than one line only "introduzindo cumulativamente, e sem repetição, os códigos
		// 01, 02 e/ou 03"; 08, as any other code, stands alone.
		if c.code(f+"Situation", w.Situation, TableSituations, Situations) && len(lines[w.NISS]) > 1 {
			switch first := sameSituation(a.Workers, lines[w.NISS], w.Situation); {
			case w.Situation != "01" && w.Situation != "02" && w.Situation != "03":
				c.add(f+"Situation", "is %s, and the worker has %d lines: only the situations 01, 02 and 03 go together", w.Situation, len(lines[w.NISS]))
			case first < i:
				c.add(f+"Situation", "repeats the situation of Workers[%d], the same worker", first)
			}
		}
		// II.4 and II.5: only situation 01 goes on to the trainings, and it has them to tell.
		switch {
		case w.Situation == SituationAttended && len(w.Records) == 0:
			c.add(f+"Records", "is required: the trainings of a worker who attended training (situation %s)", SituationAttended)
		case w.Situation != SituationAttended && len(w.Records) > 0:
			c.add(f+"Records", "is for a worker who attended training (situation %s) only", SituationAttended)
		}
		for j, r := range w.Records {
			g := fmt.Sprintf("%sRecords[%d].", f, j)
			// id_formacao_registo: the specification's example gives the annex's one training the number 1.
			if r.Training < 1 || r.Training > len(a.Trainings) {
				c.add(g+"Training", "is %d, and the annex lists %d: trainings are counted from 1", r.Training, len(a.Trainings))
			}
			c.code(g+"Initiative", r.Initiative, TableInitiatives, Initiatives) // II.9
			c.code(g+"Schedule", r.Schedule, TableSchedules, Schedules)         // II.11
			// Field 13 is the record's own, and compulsory when its initiative is the employer's.
			by := ""
			if r.Initiative == InitiativeEmployer {
				by = "the record"
			}
			c.answer(g+"Certificate", r.Certificate, TableCertificates, Certificates, by) // II.13
			if len(r.Periods) == 0 {                                                      // II.6: "uma ou mais opções"
				c.add(g+"Periods", "is required: one or more")
			}
			for k, p := range r.Periods {
				c.code(fmt.Sprintf("%sPeriods[%d]", g, k), p, TablePeriods, Periods)
			}
		}
	}
	return c.err()
}

// sameSituation returns the first of a worker's lines that has the situation.
func sameSituation(workers []Worker, lines []int, situation string) int {
	for _, i := range lines {
		if workers[i].Situation == situation {
			return i
		}
	}
	return -1
}

// Write writes the annex as the file the Relatório Único takes, once Check finds nothing wrong with it. When
// Check does, Write returns its Problems and writes nothing.
func Write(w io.Writer, a AnexoC) error {
	if err := a.Check(); err != nil {
		return err
	}
	var d doc
	d.b.WriteString(xml.Header)
	d.open("ru:relatorio_unico", "xmlns:ru", reportNS, "XML_DATA", reportVersion)
	d.open("ru:header")
	d.open("ru:aplicacao")
	d.leaf("ru:nome", a.Application.Name)
	d.leaf("ru:versao", a.Application.Version)
	d.leaf("ru:empresa", a.Application.Company)
	d.shut("ru:aplicacao")
	d.shut("ru:header")
	d.open("ru:body")
	d.open("ru:anexos")
	d.open("anexo_rfc", "xmlns", annexNS, "entidade", strconv.FormatInt(a.Entity, 10), "ano", strconv.Itoa(a.Year), "XML_DATA", annexVersion)
	d.leaf("nome_entidade", a.Name)
	d.leaf("exist_trabalhadores", map[bool]string{true: "S", false: "N"}[a.HadWorkers])
	if a.HadWorkers {
		d.open("dados_rfc")
		d.leaf("cae_31Dez", a.CAE, "tbl", TableCAE)
		d.open("formacoes")
		for _, t := range a.Trainings {
			d.open("formacao")
			d.leaf("area_educacao", t.Area, "tbl", TableAreas)
			d.leaf("modalidade", t.Modality, "tbl", TableModalities)
			d.leaf("duracao_accao", strconv.Itoa(t.Hours))
			d.leaf("entidade_formadora", t.Provider, "tbl", TableProviders)
			d.leaf("qualificacao", t.Level, "tbl", TableLevels)
			d.shut("formacao")
		}
		d.shut("formacoes")
		d.open("trabalhadores")
		for _, k := range a.Workers {
			d.open("trabalhador")
			d.leaf("ident_reg_apli", k.Scheme, "tbl", TableSchemes)
			d.leaf("niss", k.NISS)
			d.leaf("nome", k.Name)
			d.leaf("situacao_freq", k.Situation, "tbl", TableSituations)
			if len(k.Records) > 0 {
				d.open("registos")
				for _, r := range k.Records {
					d.open("registo")
					d.leaf("id_formacao_registo", strconv.Itoa(r.Training))
					d.leaf("iniciativa", r.Initiative, "tbl", TableInitiatives)
					d.leaf("horario_formacao", r.Schedule, "tbl", TableSchedules)
					d.leaf("diploma", r.Certificate, "tbl", TableCertificates)
					d.open("periodos_ref")
					for _, p := range r.Periods {
						d.leaf("periodo_ref", p, "tbl", TablePeriods)
					}
					d.shut("periodos_ref")
					d.shut("registo")
				}
				d.shut("registos")
			}
			d.shut("trabalhador")
		}
		d.shut("trabalhadores")
		d.shut("dados_rfc")
	}
	d.shut("anexo_rfc")
	d.shut("ru:anexos")
	d.shut("ru:body")
	d.shut("ru:relatorio_unico")
	_, err := w.Write(d.b.Bytes())
	return err
}

// doc writes an XML document one element to a line, indented by its depth. A text keeps every character it
// was given: the schemas count them.
type doc struct {
	b     bytes.Buffer
	depth int
}

func (d *doc) start(tag string, attrs []string) {
	d.b.WriteString(strings.Repeat(" ", d.depth) + "<" + tag)
	for i := 0; i+1 < len(attrs); i += 2 {
		d.b.WriteString(" " + attrs[i] + `="`)
		xml.EscapeText(&d.b, []byte(attrs[i+1]))
		d.b.WriteString(`"`)
	}
	d.b.WriteString(">")
}

func (d *doc) open(tag string, attrs ...string) {
	d.start(tag, attrs)
	d.b.WriteString("\n")
	d.depth++
}

func (d *doc) shut(tag string) {
	d.depth--
	d.b.WriteString(strings.Repeat(" ", d.depth) + "</" + tag + ">\n")
}

func (d *doc) leaf(tag, text string, attrs ...string) {
	d.start(tag, attrs)
	xml.EscapeText(&d.b, []byte(text))
	d.b.WriteString("</" + tag + ">\n")
}

// Read reads the Anexo C of a Relatório Único file, Write's or another program's. It reads what the file
// says and checks none of it: Check does.
func Read(r io.Reader) (AnexoC, error) {
	var f struct {
		XMLName xml.Name `xml:"http://www.gep.msess.gov.pt/sguri/ru relatorio_unico"`
		Version string   `xml:"XML_DATA,attr"`
		App     struct {
			Name    string `xml:"nome"`
			Version string `xml:"versao"`
			Company string `xml:"empresa"`
		} `xml:"header>aplicacao"`
		Annexes struct {
			C *struct {
				Entity  int64  `xml:"entidade,attr"`
				Year    int    `xml:"ano,attr"`
				Version string `xml:"XML_DATA,attr"`
				Name    string `xml:"nome_entidade"`
				Had     string `xml:"exist_trabalhadores"`
				Data    struct {
					CAE       string `xml:"cae_31Dez"`
					Trainings []struct {
						Area     string `xml:"area_educacao"`
						Modality string `xml:"modalidade"`
						Hours    int    `xml:"duracao_accao"`
						Provider string `xml:"entidade_formadora"`
						Level    string `xml:"qualificacao"`
					} `xml:"formacoes>formacao"`
					Workers []struct {
						Scheme    string `xml:"ident_reg_apli"`
						NISS      string `xml:"niss"`
						Name      string `xml:"nome"`
						Situation string `xml:"situacao_freq"`
						Records   []struct {
							Training    int      `xml:"id_formacao_registo"`
							Initiative  string   `xml:"iniciativa"`
							Schedule    string   `xml:"horario_formacao"`
							Certificate string   `xml:"diploma"`
							Periods     []string `xml:"periodos_ref>periodo_ref"`
						} `xml:"registos>registo"`
					} `xml:"trabalhadores>trabalhador"`
				} `xml:"dados_rfc"`
			} `xml:"http://www.gep.msess.gov.pt/sguri/ru/anexo_rfc anexo_rfc"`
		} `xml:"body>anexos"`
	}
	if err := xml.NewDecoder(r).Decode(&f); err != nil {
		return AnexoC{}, fmt.Errorf("not a Relatório Único file: %w", err)
	}
	x := f.Annexes.C
	switch {
	case x == nil:
		return AnexoC{}, fmt.Errorf("the file has no Anexo C (anexo_rfc)")
	case f.Version != reportVersion || x.Version != annexVersion:
		return AnexoC{}, fmt.Errorf("the file's structure is %q, its Anexo C's %q: this version of the package reads %s and %s, of %d",
			f.Version, x.Version, reportVersion, annexVersion, ReferenceYear)
	case x.Had != "S" && x.Had != "N":
		return AnexoC{}, fmt.Errorf("the file answers question I.1 (exist_trabalhadores) with %q, neither S nor N", x.Had)
	}
	a := AnexoC{Application: Application{f.App.Name, f.App.Version, f.App.Company}, Year: x.Year, Entity: x.Entity,
		Name: x.Name, HadWorkers: x.Had == "S", CAE: x.Data.CAE}
	for _, t := range x.Data.Trainings {
		a.Trainings = append(a.Trainings, Training{t.Area, t.Modality, t.Hours, t.Provider, t.Level})
	}
	for _, w := range x.Data.Workers {
		k := Worker{Scheme: w.Scheme, NISS: w.NISS, Name: w.Name, Situation: w.Situation}
		for _, r := range w.Records {
			k.Records = append(k.Records, Record{r.Training, r.Initiative, r.Schedule, r.Certificate, r.Periods})
		}
		a.Workers = append(a.Workers, k)
	}
	return a, nil
}
