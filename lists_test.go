package ru

import (
	"strings"
	"testing"
)

// lists are the tables of an Anexo C, by the name the file gives each.
var lists = map[string][]Code{
	TableCAE: CAE, TableSchemes: Schemes, TableSituations: Situations, TablePeriods: Periods, TableAreas: Areas, TableModalities: Modalities,
	TableInitiatives: Initiatives, TableSchedules: Schedules, TableProviders: Providers, TableCertificates: Certificates, TableLevels: Levels,
}

// The checks name a few codes. A later edition of the workbook that moved one of them would change what a
// check means, so each is here by its table's own name for it.
func TestTheListsHoldTheCodesTheChecksName(t *testing.T) {
	if listsYear != ReferenceYear {
		t.Errorf("the lists are of %d, and the package of %d", listsYear, ReferenceYear)
	}
	for _, tc := range []struct {
		list       []Code
		code, name string
	}{
		{Schemes, SchemeNISS, "Segurança social"},
		{Situations, SituationAttended, "Frequentou formação profissional no ano de referência"},
		{Situations, "02", "Recebeu compensação monetária ou crédito de horas em substituição da frequência de formação"},
		{Situations, "03", "Em substituição da frequência a formação profissional usou as horas respetivas"},
		{Situations, "08", "Outra situação"},
		{Initiatives, InitiativeEmployer, "Da responsabilidade do empregador"},
	} {
		if c, ok := Find(tc.list, tc.code); !ok || !strings.HasPrefix(c.Name, tc.name) {
			t.Errorf("the code %s is %q, want %q", tc.code, c.Name, tc.name)
		}
	}
	// The code for unknown: each table that has one has it where the checks look, and no other table has one.
	for table, list := range lists {
		got := ""
		for _, c := range list {
			if strings.HasPrefix(c.Name, "Desconhecid") {
				got += c.Code + " "
			}
		}
		if want := unknown[table]; strings.TrimSpace(got) != want {
			t.Errorf("%s: the codes for unknown are %q, and the checks take %q", table, got, want)
		}
	}
	// The file names its table of activities for its five digits.
	for _, c := range CAE {
		if len(c.Code) != 5 || strings.Trim(c.Code, "0123456789") != "" {
			t.Errorf("the activity %q is not of five digits", c.Code)
		}
	}
}
