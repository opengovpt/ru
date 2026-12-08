// Package ru holds what an employer sends the Relatório Único, the report every Portuguese employer owes the
// State each year, for its Anexo C, the Relatório Anual da Formação Contínua: the annex's fields, its checks
// and the XML file the Relatório Único takes.
//
// The file is the one the Relatório Único's launcher submits and its service submitRFC carries. Write checks
// an annex against the Relatório Único's own schemas and validation rules first, and writes nothing when
// something is wrong: its error is then Problems, naming each field, such as "Workers[2].NISS". Read reads a
// file back.
//
// The package follows the dossier of reference year 2025: the technical specification v1.0 of April 2026,
// the schemas relatorio-rfc 3.2.14 and anexo-rfc 1.2.14, and the workbook "Validações Externas RU2025". The
// dossier names the code tables and does not hold their codes: the Relatório Único serves them, year by
// year, through its service getCodes. A caller that has them passes them as Tables, and each code is then
// checked against its table.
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

// Tables are a year's code tables, each under the name the file gives it (its attribute tbl), such as
// TableModalities. A table that is absent or empty checks nothing.
type Tables map[string][]Code

// The tables an Anexo C takes its codes from, by the name the file gives each. The numbers are those of the
// Relatório Único's own list of tables.
const (
	TableCAE          = "RU_CAE_5DIG" // Tabela 04, Classificação Portuguesa das Actividades Económicas (CAE)
	TableSchemes      = "RU_REREAP"   // Tabela 11, Regime de reforma aplicado
	TableSituations   = "RU_SITFREQ"  // Tabela 28, Situação face à frequência de formação profissional
	TablePeriods      = "RU_PEDREF"   // Tabela 29, Período de referência da formação
	TableAreas        = "RU_AREAFORM" // Tabela 30, Área de educação/formação da ação
	TableModalities   = "RU_MODAL"    // Tabela 31, Modalidade da formação
	TableInitiatives  = "RU_INICIAT"  // Tabela 32, Iniciativa da formação
	TableSchedules    = "RU_HORFORM"  // Tabela 33, Horário da formação
	TableProviders    = "RU_ENTFORM"  // Tabela 34, Entidade formadora
	TableCertificates = "RU_DIPLOM"   // Tabela 35, Tipo de certificado/diploma
	TableLevels       = "RU_QUALIF"   // Tabela 36, Nível de qualificação da formação
)

// The two codes the Relatório Único's validation rules name.
const (
	// SchemeNISS is the pension scheme (Regime de reforma aplicado) whose number must be a worker's NISS.
	SchemeNISS = "1"
	// SituationAttended is the situation "Frequentou formação profissional no ano de referência": the only
	// one that carries records of training.
	SituationAttended = "01"
)
