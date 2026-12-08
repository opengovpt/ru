// Package ru holds what an employer sends the Relatório Único, the report every Portuguese employer owes the
// State each year, for its Anexo C, the Relatório Anual da Formação Contínua: the annex's fields, its checks
// and the XML file the Relatório Único takes.
//
// The file is the one the Relatório Único's launcher submits and its service submitRFC carries. Write checks
// an annex against the Relatório Único's own schemas and validation rules first, and writes nothing when
// something is wrong: its error is then Problems, naming each field, such as "Workers[2].NISS". Read reads a
// file back.
//
// The package follows the Relatório Único's documents for reference year 2025: the technical specification
// v1.0 of April 2026, the schemas relatorio-rfc 3.2.14 and anexo-rfc 1.2.14, the workbook "Validações Externas
// RU2025", and the workbook of codes, version 1.2, whose tables are this package's lists, such as Modalities.
// Each code of an annex must be in its table. Three checks follow the Relatório Único's test service where
// the documents do not say: see AnexoC.Check.
//
// The package uses only the standard library and never contacts the Relatório Único.
package ru

// ReferenceYear is the year whose Anexo C this version of the package writes and reads. Each year's report
// has its own schemas and tables.
const ReferenceYear = 2025

// Code is one value of a Relatório Único table: what a file holds, and the name the table gives it.
type Code struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

// Find returns the entry of list whose code is code.
func Find(list []Code, code string) (Code, bool) {
	for _, c := range list {
		if c.Code == code {
			return c, true
		}
	}
	return Code{}, false
}

// The tables an Anexo C takes its codes from, by the name the file gives each (its attribute tbl). Each one's
// codes are a list of this package, and a field's code must be in its list. The lists are those of the
// workbook of codes for ReferenceYear; a program that holds a later edition of a table assigns it to its
// list before it checks an annex.
const (
	TableCAE          = "RU_CAE_5DIG" // Tabela 04, the list CAE
	TableSchemes      = "RU_REREAP"   // Tabela 11, Schemes
	TableSituations   = "RU_SITFREQ"  // Tabela 28, Situations
	TablePeriods      = "RU_PEDREF"   // Tabela 29, Periods
	TableAreas        = "RU_AREAFORM" // Tabela 30, Areas
	TableModalities   = "RU_MODAL"    // Tabela 31, Modalities
	TableInitiatives  = "RU_INICIAT"  // Tabela 32, Initiatives
	TableSchedules    = "RU_HORFORM"  // Tabela 33, Schedules
	TableProviders    = "RU_ENTFORM"  // Tabela 34, Providers
	TableCertificates = "RU_DIPLOM"   // Tabela 35, Certificates
	TableLevels       = "RU_QUALIF"   // Tabela 36, Levels
)

// The codes the Relatório Único's validation rules turn on.
const (
	// SchemeNISS is the pension scheme "Segurança social": its number must be a worker's NISS, and no other
	// scheme takes a NISS.
	SchemeNISS = "1"
	// SituationAttended is the situation "Frequentou formação profissional no ano de referência": the only
	// one that carries records of training.
	SituationAttended = "01"
	// InitiativeEmployer is the initiative "Da responsabilidade do empregador": what a worker attended under
	// it has an answer in every field, and none of them is its table's code for unknown.
	InitiativeEmployer = "01"
)

// unknown is the code named "Desconhecido" or "Desconhecida" of each table that has one: the answer of an
// employer who does not know. The five tables are those of the five fields that the sheet "Campos de resposta
// obrigatória" leaves optional under the initiatives 02 and 03.
var unknown = map[string]string{TableAreas: "999", TableModalities: "99", TableProviders: "99", TableCertificates: "99", TableLevels: "99"}
