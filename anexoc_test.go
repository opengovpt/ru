package ru

import (
	"bytes"
	"errors"
	"reflect"
	"strings"
	"testing"
)

// annex is a made-up employer's year: two trainings, and four lines for three workers.
func annex() AnexoC {
	return AnexoC{
		Application: Application{"folha-exemplo", "1.0", "Exemplo & Teste, Lda."},
		Year:        2025, Entity: 100001, Name: "Exemplo & Teste, Lda.", HadWorkers: true, CAE: "62100",
		Trainings: []Training{
			{Area: "481", Modality: "06", Hours: 35, Provider: "02", Level: "04"},
			{Area: "862", Modality: "02", Hours: 8, Provider: "01", Level: "09"},
		},
		Workers: []Worker{
			{Scheme: "1", NISS: "11234567892", Name: "Maria Exemplo Teste", Situation: "01", Records: []Record{
				{Training: 1, Initiative: "01", Schedule: "01", Certificate: "02", Periods: []string{"01", "02"}},
				{Training: 2, Initiative: "02", Schedule: "02", Certificate: "01", Periods: []string{"03"}},
			}},
			{Scheme: "1", NISS: "11234567892", Name: "Maria Exemplo Teste", Situation: "02"},
			{Scheme: "1", NISS: "12345678902", Name: "Rui Exemplo Teste", Situation: "08"},
			{Scheme: "2", NISS: "CGA 000123", Name: "Ana Exemplo Teste", Situation: "01", Records: []Record{
				{Training: 2, Initiative: "01", Schedule: "01", Certificate: "01", Periods: []string{"01"}},
			}},
		},
	}
}

func fields(t *testing.T, err error) []string {
	t.Helper()
	var p Problems
	if !errors.As(err, &p) {
		t.Fatalf("want Problems, got %v", err)
	}
	var f []string
	for _, x := range p {
		f = append(f, x.Field)
	}
	return f
}

const file = `<?xml version="1.0" encoding="UTF-8"?>
<ru:relatorio_unico xmlns:ru="http://www.gep.msess.gov.pt/sguri/ru" XML_DATA="3.2.14">
 <ru:header>
  <ru:aplicacao>
   <ru:nome>folha-exemplo</ru:nome>
   <ru:versao>1.0</ru:versao>
   <ru:empresa>Exemplo &amp; Teste, Lda.</ru:empresa>
  </ru:aplicacao>
 </ru:header>
 <ru:body>
  <ru:anexos>
   <anexo_rfc xmlns="http://www.gep.msess.gov.pt/sguri/ru/anexo_rfc" entidade="100001" ano="2025" XML_DATA="1.2.14">
    <nome_entidade>Exemplo &amp; Teste, Lda.</nome_entidade>
    <exist_trabalhadores>S</exist_trabalhadores>
    <dados_rfc>
     <cae_31Dez tbl="RU_CAE_5DIG">62100</cae_31Dez>
     <formacoes>
      <formacao>
       <area_educacao tbl="RU_AREAFORM">481</area_educacao>
       <modalidade tbl="RU_MODAL">06</modalidade>
       <duracao_accao>35</duracao_accao>
       <entidade_formadora tbl="RU_ENTFORM">02</entidade_formadora>
       <qualificacao tbl="RU_QUALIF">04</qualificacao>
      </formacao>
      <formacao>
       <area_educacao tbl="RU_AREAFORM">862</area_educacao>
       <modalidade tbl="RU_MODAL">02</modalidade>
       <duracao_accao>8</duracao_accao>
       <entidade_formadora tbl="RU_ENTFORM">01</entidade_formadora>
       <qualificacao tbl="RU_QUALIF">09</qualificacao>
      </formacao>
     </formacoes>
     <trabalhadores>
      <trabalhador>
       <ident_reg_apli tbl="RU_REREAP">1</ident_reg_apli>
       <niss>11234567892</niss>
       <nome>Maria Exemplo Teste</nome>
       <situacao_freq tbl="RU_SITFREQ">01</situacao_freq>
       <registos>
        <registo>
         <id_formacao_registo>1</id_formacao_registo>
         <iniciativa tbl="RU_INICIAT">01</iniciativa>
         <horario_formacao tbl="RU_HORFORM">01</horario_formacao>
         <diploma tbl="RU_DIPLOM">02</diploma>
         <periodos_ref>
          <periodo_ref tbl="RU_PEDREF">01</periodo_ref>
          <periodo_ref tbl="RU_PEDREF">02</periodo_ref>
         </periodos_ref>
        </registo>
        <registo>
         <id_formacao_registo>2</id_formacao_registo>
         <iniciativa tbl="RU_INICIAT">02</iniciativa>
         <horario_formacao tbl="RU_HORFORM">02</horario_formacao>
         <diploma tbl="RU_DIPLOM">01</diploma>
         <periodos_ref>
          <periodo_ref tbl="RU_PEDREF">03</periodo_ref>
         </periodos_ref>
        </registo>
       </registos>
      </trabalhador>
      <trabalhador>
       <ident_reg_apli tbl="RU_REREAP">1</ident_reg_apli>
       <niss>11234567892</niss>
       <nome>Maria Exemplo Teste</nome>
       <situacao_freq tbl="RU_SITFREQ">02</situacao_freq>
      </trabalhador>
      <trabalhador>
       <ident_reg_apli tbl="RU_REREAP">1</ident_reg_apli>
       <niss>12345678902</niss>
       <nome>Rui Exemplo Teste</nome>
       <situacao_freq tbl="RU_SITFREQ">08</situacao_freq>
      </trabalhador>
      <trabalhador>
       <ident_reg_apli tbl="RU_REREAP">2</ident_reg_apli>
       <niss>CGA 000123</niss>
       <nome>Ana Exemplo Teste</nome>
       <situacao_freq tbl="RU_SITFREQ">01</situacao_freq>
       <registos>
        <registo>
         <id_formacao_registo>2</id_formacao_registo>
         <iniciativa tbl="RU_INICIAT">01</iniciativa>
         <horario_formacao tbl="RU_HORFORM">01</horario_formacao>
         <diploma tbl="RU_DIPLOM">01</diploma>
         <periodos_ref>
          <periodo_ref tbl="RU_PEDREF">01</periodo_ref>
         </periodos_ref>
        </registo>
       </registos>
      </trabalhador>
     </trabalhadores>
    </dados_rfc>
   </anexo_rfc>
  </ru:anexos>
 </ru:body>
</ru:relatorio_unico>
`

const fileOfNone = `<?xml version="1.0" encoding="UTF-8"?>
<ru:relatorio_unico xmlns:ru="http://www.gep.msess.gov.pt/sguri/ru" XML_DATA="3.2.14">
 <ru:header>
  <ru:aplicacao>
   <ru:nome>folha-exemplo</ru:nome>
   <ru:versao>1.0</ru:versao>
   <ru:empresa>Exemplo &amp; Teste, Lda.</ru:empresa>
  </ru:aplicacao>
 </ru:header>
 <ru:body>
  <ru:anexos>
   <anexo_rfc xmlns="http://www.gep.msess.gov.pt/sguri/ru/anexo_rfc" entidade="100001" ano="2025" XML_DATA="1.2.14">
    <nome_entidade>Exemplo &amp; Teste, Lda.</nome_entidade>
    <exist_trabalhadores>N</exist_trabalhadores>
   </anexo_rfc>
  </ru:anexos>
 </ru:body>
</ru:relatorio_unico>
`

// none is an annex that answers no to question I.1.
func none() AnexoC {
	a := annex()
	a.HadWorkers, a.CAE, a.Trainings, a.Workers = false, "", nil, nil
	return a
}

func TestWriteWritesTheFileOfTheSchemas(t *testing.T) {
	for name, tc := range map[string]struct {
		a    AnexoC
		want string
	}{"an annex": {annex(), file}, "an annex that answers no": {none(), fileOfNone}} {
		var b bytes.Buffer
		if err := Write(&b, tc.a); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := b.String(); got != tc.want {
			t.Errorf("%s: wrote\n%s\nwant\n%s", name, got, tc.want)
		}
	}
}

func TestReadReadsBackWhatWriteWrote(t *testing.T) {
	odd := annex()
	odd.Name, odd.Workers[3].NISS, odd.Workers[3].Name = `<"Aspas" & 'plicas'>`, " A<1>&2 ", "Ana  d'Exemplo Teste "
	for name, a := range map[string]AnexoC{"an annex": annex(), "an annex that answers no": none(), "odd characters": odd} {
		var b bytes.Buffer
		if err := Write(&b, a); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		got, err := Read(&b)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !reflect.DeepEqual(got, a) {
			t.Errorf("%s: read\n%+v\nwrote\n%+v", name, got, a)
		}
	}
}

func TestReadRefusesWhatIsNotThisYearsAnexoC(t *testing.T) {
	for name, tc := range map[string]struct{ file, want string }{
		"another document":             {`<html></html>`, "not a Relatório Único file"},
		"another namespace":            {strings.Replace(file, "sguri/ru\"", "sguri/outro\"", 1), "not a Relatório Único file"},
		"a report with another annex":  {strings.ReplaceAll(file, "anexo_rfc", "anexo_sst"), "no Anexo C"},
		"an annex of another schema":   {strings.Replace(file, "sguri/ru/anexo_rfc", "sguri/ru/anexo_outro", 1), "no Anexo C"},
		"another report structure":     {strings.Replace(file, `"3.2.14"`, `"3.2.15"`, 1), "structure"},
		"another annex structure":      {strings.Replace(file, `"1.2.14"`, `"1.2.13"`, 1), "structure"},
		"an answer that is not S or N": {strings.Replace(file, ">S<", ">X<", 1), "neither S nor N"},
		"hours that are not a number":  {strings.Replace(file, ">35<", ">muitas<", 1), "not a Relatório Único file"},
		"nothing":                      {"", "not a Relatório Único file"},
	} {
		a, err := Read(strings.NewReader(tc.file))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: error %v, want one with %q", name, err, tc.want)
		}
		if !reflect.DeepEqual(a, AnexoC{}) {
			t.Errorf("%s: read %+v with the error", name, a)
		}
	}
}

// Read takes a file whatever prefixes it gives the two namespaces, and reads what it says without checking it.
func TestReadTakesAnotherProgramsFile(t *testing.T) {
	other := strings.NewReplacer("ru:", "", "xmlns:ru=", "xmlns=", "<anexo_rfc xmlns=", "<c:anexo_rfc xmlns:c=", "</anexo_rfc>", "</c:anexo_rfc>",
		">35<", "> 1761 <", ">62100<", ">620<").Replace(file)
	for _, tag := range []string{"nome_entidade", "exist_trabalhadores", "dados_rfc", "cae_31Dez", "formacoes", "formacao", "area_educacao", "modalidade",
		"duracao_accao", "entidade_formadora", "qualificacao", "trabalhadores", "trabalhador", "ident_reg_apli", "niss", "nome", "situacao_freq",
		"registos", "registo", "id_formacao_registo", "iniciativa", "horario_formacao", "diploma", "periodos_ref", "periodo_ref"} {
		other = strings.NewReplacer("<"+tag+">", "<c:"+tag+">", "<"+tag+" ", "<c:"+tag+" ", "</"+tag+">", "</c:"+tag+">").Replace(other)
	}
	got, err := Read(strings.NewReader(other))
	if err != nil {
		t.Fatal(err)
	}
	want := annex()
	want.CAE, want.Trainings[0].Hours = "620", 1761
	if !reflect.DeepEqual(got, want) {
		t.Errorf("read\n%+v\nwant\n%+v", got, want)
	}
	if f := fields(t, got.Check()); !reflect.DeepEqual(f, []string{"CAE", "Trainings[0].Hours"}) {
		t.Errorf("problems %q", f)
	}
}

func TestCheckFindsNothingWrongWithAnAnnex(t *testing.T) {
	for name, a := range map[string]AnexoC{"an annex": annex(), "an annex that answers no": none()} {
		if err := a.Check(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	// An annex that answers yes lists a worker, who need not have attended training: then it lists no training.
	a := annex()
	a.Trainings, a.Workers = nil, a.Workers[1:3]
	if err := a.Check(); err != nil {
		t.Errorf("an annex that answers yes, and no one attended training: %v", err)
	}
}

func TestCheckNamesEachField(t *testing.T) {
	long := strings.Repeat("ã", 71)
	for name, tc := range map[string]struct {
		change func(a *AnexoC)
		want   []string
	}{
		"no application":            {func(a *AnexoC) { a.Application = Application{} }, []string{"Application.Name", "Application.Version", "Application.Company"}},
		"a blank version":           {func(a *AnexoC) { a.Application.Version = " " }, []string{"Application.Version"}},
		"another year":              {func(a *AnexoC) { a.Year = 2024 }, []string{"Year"}},
		"no year":                   {func(a *AnexoC) { a.Year = 0 }, []string{"Year"}},
		"no entity":                 {func(a *AnexoC) { a.Entity = 0 }, []string{"Entity"}},
		"a negative entity":         {func(a *AnexoC) { a.Entity = -5 }, []string{"Entity"}},
		"no name":                   {func(a *AnexoC) { a.Name = "" }, []string{"Name"}},
		"a name of 71":              {func(a *AnexoC) { a.Name = long }, []string{"Name"}},
		"a name with a line break":  {func(a *AnexoC) { a.Name = "Exemplo\nTeste" }, []string{"Name"}},
		"a name with a broken byte": {func(a *AnexoC) { a.Name = "Exemplo\xffTeste" }, []string{"Name"}},
		"a name with U+FFFE":        {func(a *AnexoC) { a.Name = "Exemplo\ufffeTeste" }, []string{"Name"}},
		"a name with U+FFFF":        {func(a *AnexoC) { a.Name = "Exemplo\uffffTeste" }, []string{"Name"}},
		"a code with a tab":         {func(a *AnexoC) { a.Trainings[0].Area = "48\t1" }, []string{"Trainings[0].Area"}},
		"no CAE":                    {func(a *AnexoC) { a.CAE = "" }, []string{"CAE"}},
		"a blank scheme":            {func(a *AnexoC) { a.Workers[3].Scheme = " " }, []string{"Workers[3].Scheme"}},
		"a training with nothing": {func(a *AnexoC) { a.Trainings[1] = Training{} },
			[]string{"Trainings[1].Area", "Trainings[1].Modality", "Trainings[1].Hours", "Trainings[1].Provider", "Trainings[1].Level"}},
		"1761 hours":                               {func(a *AnexoC) { a.Trainings[0].Hours = 1761 }, []string{"Trainings[0].Hours"}},
		"negative hours":                           {func(a *AnexoC) { a.Trainings[0].Hours = -8 }, []string{"Trainings[0].Hours"}},
		"a worker with nothing":                    {func(a *AnexoC) { a.Workers[2] = Worker{} }, []string{"Workers[2].Scheme", "Workers[2].NISS", "Workers[2].Name", "Workers[2].Situation"}},
		"a number of 21 characters":                {func(a *AnexoC) { a.Workers[3].NISS = strings.Repeat("7", 21) }, []string{"Workers[3].NISS"}},
		"scheme 1, a wrong check digit":            {func(a *AnexoC) { a.Workers[2].NISS = "12345678903" }, []string{"Workers[2].NISS"}},
		"scheme 1, a legal person's NISS":          {func(a *AnexoC) { a.Workers[2].NISS = "20000000001" }, []string{"Workers[2].NISS"}},
		"scheme 1, another number":                 {func(a *AnexoC) { a.Workers[2].NISS = "CGA 000999" }, []string{"Workers[2].NISS"}},
		"another scheme, a worker's NISS":          {func(a *AnexoC) { a.Workers[3].NISS = "10000000000" }, []string{"Workers[3].Scheme"}},
		"another scheme, a legal person's NISS":    {func(a *AnexoC) { a.Workers[3].NISS = "20000000001" }, []string{"Workers[3].Scheme"}},
		"a scheme the table lacks, a NISS":         {func(a *AnexoC) { a.Workers[2].Scheme = "3" }, []string{"Workers[2].Scheme"}},
		"yes, and no worker":                       {func(a *AnexoC) { a.Trainings, a.Workers = nil, nil }, []string{"Workers"}},
		"yes, trainings and no worker":             {func(a *AnexoC) { a.Workers = nil }, []string{"Trainings[0]", "Trainings[1]", "Workers"}},
		"a training no record names":               {func(a *AnexoC) { a.Trainings = append(a.Trainings, a.Trainings[0]) }, []string{"Trainings[2]"}},
		"the first training, named by no record":   {func(a *AnexoC) { a.Workers[0].Records = a.Workers[0].Records[1:] }, []string{"Trainings[0]"}},
		"a worker's name of two letters":           {func(a *AnexoC) { a.Workers[2].Name = "Rá" }, []string{"Workers[2].Name"}},
		"a name of two letters between blanks":     {func(a *AnexoC) { a.Workers[2].Name = "  Rá  " }, []string{"Workers[2].Name"}},
		"a worker's name of 71":                    {func(a *AnexoC) { a.Workers[2].Name = long }, []string{"Workers[2].Name"}},
		"a situation twice":                        {func(a *AnexoC) { a.Workers[1].Situation = "01"; a.Workers[1].Records = a.Workers[0].Records }, []string{"Workers[1].Situation"}},
		"situation 08 beside another":              {func(a *AnexoC) { a.Workers[1].Situation = "08" }, []string{"Workers[1].Situation"}},
		"a situation that does not go with others": {func(a *AnexoC) { a.Workers[0].Situation, a.Workers[0].Records = "04", nil }, []string{"Trainings[0]", "Workers[0].Situation"}},
		"attended, and no record":                  {func(a *AnexoC) { a.Workers[3].Records = nil }, []string{"Workers[3].Records"}},
		"did not attend, and a record":             {func(a *AnexoC) { a.Workers[2].Records = a.Workers[3].Records }, []string{"Workers[2].Records"}},
		"a record with nothing": {func(a *AnexoC) { a.Workers[0].Records[1] = Record{} },
			[]string{"Workers[0].Records[1].Training", "Workers[0].Records[1].Initiative", "Workers[0].Records[1].Schedule", "Workers[0].Records[1].Certificate", "Workers[0].Records[1].Periods"}},
		"a record of a training the annex lacks": {func(a *AnexoC) { a.Workers[3].Records[0].Training = 3 }, []string{"Workers[3].Records[0].Training"}},
		"a blank period":                         {func(a *AnexoC) { a.Workers[0].Records[0].Periods[1] = " " }, []string{"Workers[0].Records[0].Periods[1]"}},
		"no, with the rest filled":               {func(a *AnexoC) { a.HadWorkers = false }, []string{"CAE", "Trainings", "Workers"}},
	} {
		a := annex()
		tc.change(&a)
		if got := fields(t, a.Check()); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: problems %q, want %q", name, got, tc.want)
		}
	}
}

func TestCheckTakesTheEdges(t *testing.T) {
	a := annex()
	a.Name = strings.Repeat("ã", 70)
	a.Trainings[0].Hours, a.Trainings[1].Hours = 1, 1760
	a.Workers[2].Name, a.Workers[3].Name, a.Workers[3].NISS = "Rui", strings.Repeat("ã", 70), strings.Repeat("7", 20)
	// The same worker in each of the situations that go together, and two workers without a number in none.
	a.Workers = append(a.Workers, Worker{Scheme: "1", NISS: "11234567892", Name: "Maria Exemplo Teste", Situation: "03"})
	if err := a.Check(); err != nil {
		t.Error(err)
	}
	// Under another scheme, eleven digits that are no NISS: the first is not 1 or 2, or the last is not the check digit.
	a.Workers = append(a.Workers, Worker{Scheme: "8", NISS: "31234567894", Name: "Eva Exemplo Teste", Situation: "08"},
		Worker{Scheme: "2", NISS: "10000000001", Name: "Ivo Exemplo Teste", Situation: "08"})
	if err := a.Check(); err != nil {
		t.Error(err)
	}
	a.Workers = append(a.Workers, Worker{Scheme: "2", Name: "Sem Número Um", Situation: "08"}, Worker{Scheme: "2", Name: "Sem Número Dois", Situation: "08"})
	if got := fields(t, a.Check()); !reflect.DeepEqual(got, []string{"Workers[7].NISS", "Workers[8].NISS"}) {
		t.Errorf("two workers without a number: problems %q", got)
	}
}

// Three rules are the Relatório Único's test service's: no document states them.
func TestCheckAppliesTheRulesOfTheTestService(t *testing.T) {
	a := annex()
	a.Trainings = append(a.Trainings, a.Trainings[0])
	a.Workers[3].NISS = "20000000001"
	want := "Trainings[2]: is named by no record: the Relatório Único takes a training only with a worker who attended it; " +
		"Workers[3].Scheme: is 2, and the number is a NISS: a Segurança Social number goes under the scheme 1"
	if err := a.Check(); err == nil || err.Error() != want {
		t.Errorf("error %v\nwant  %s", err, want)
	}
	a.Trainings, a.Workers = nil, nil
	want = "Workers: is required: an annex that answers yes to question I.1 (HadWorkers) lists one worker or more"
	if err := a.Check(); err == nil || err.Error() != want {
		t.Errorf("error %v\nwant  %s", err, want)
	}
}

// Each field that holds a code takes only a code of its table, and says which table.
func TestCheckLooksEachCodeUpInItsTable(t *testing.T) {
	for field, tc := range map[string]struct {
		set   func(a *AnexoC, code string)
		table string
		not   []string // codes the table lacks: the first is one another table has
	}{
		"CAE":                               {func(a *AnexoC, c string) { a.CAE = c }, TableCAE, []string{"481", "62010", "6210", "J"}},
		"Trainings[0].Area":                 {func(a *AnexoC, c string) { a.Trainings[0].Area = c }, TableAreas, []string{"06", "480", "4810"}},
		"Trainings[0].Modality":             {func(a *AnexoC, c string) { a.Trainings[0].Modality = c }, TableModalities, []string{"481", "09", "6"}},
		"Trainings[0].Provider":             {func(a *AnexoC, c string) { a.Trainings[0].Provider = c }, TableProviders, []string{"481", "10", "2"}},
		"Trainings[0].Level":                {func(a *AnexoC, c string) { a.Trainings[0].Level = c }, TableLevels, []string{"481", "10", "4"}},
		"Workers[3].Scheme":                 {func(a *AnexoC, c string) { a.Workers[3].Scheme = c }, TableSchemes, []string{"01", "3", "4"}},
		"Workers[2].Situation":              {func(a *AnexoC, c string) { a.Workers[2].Situation = c }, TableSituations, []string{"8", "04", "99"}},
		"Workers[0].Records[1].Initiative":  {func(a *AnexoC, c string) { a.Workers[0].Records[1].Initiative = c }, TableInitiatives, []string{"1", "04", "99"}},
		"Workers[0].Records[1].Schedule":    {func(a *AnexoC, c string) { a.Workers[0].Records[1].Schedule = c }, TableSchedules, []string{"1", "04", "99"}},
		"Workers[0].Records[1].Certificate": {func(a *AnexoC, c string) { a.Workers[0].Records[1].Certificate = c }, TableCertificates, []string{"481", "09", "1"}},
		"Workers[0].Records[1].Periods[0]":  {func(a *AnexoC, c string) { a.Workers[0].Records[1].Periods[0] = c }, TablePeriods, []string{"1", "04", "99"}},
	} {
		for _, code := range tc.not {
			a := annex()
			tc.set(&a, code)
			err := a.Check()
			if got := fields(t, err); !reflect.DeepEqual(got, []string{field}) {
				t.Errorf("%s %q: problems %q", field, code, got)
			} else if want := field + ": is not in the table " + tc.table; err.Error() != want {
				t.Errorf("%s %q: error %q, want %q", field, code, err, want)
			}
		}
	}
}

// A program that holds a later edition of a table assigns it to its list.
func TestCheckTakesTheListAsItIs(t *testing.T) {
	was := Modalities
	t.Cleanup(func() { Modalities = was })
	Modalities = []Code{{"02", "Uma modalidade"}, {"10", "Uma modalidade nova"}}
	a := annex()
	if got := fields(t, a.Check()); !reflect.DeepEqual(got, []string{"Trainings[0].Modality"}) {
		t.Errorf("a code the later table dropped: problems %q", got)
	}
	a.Trainings[0].Modality = "10"
	if err := a.Check(); err != nil {
		t.Errorf("a code the later table added: %v", err)
	}
}

// Under the employer's initiative a field is compulsory, so its code is not the one for unknown: the four
// fields of a training once a record of it is the employer's, and the certificate of such a record.
func TestCheckAsksTheEmployersInitiativeForAnAnswer(t *testing.T) {
	// Every code for unknown goes under the worker's initiative: training 2 has one record at Maria's
	// initiative, once Ana's is hers too.
	a := annex()
	a.Workers[3].Records[0].Initiative = "02"
	a.Trainings[1] = Training{Area: "999", Modality: "99", Hours: 8, Provider: "99", Level: "99"}
	a.Workers[0].Records[1].Certificate, a.Workers[3].Records[0].Certificate = "99", "99"
	if err := a.Check(); err != nil {
		t.Errorf("unknown under the worker's initiative: %v", err)
	}
	a.Workers[0].Records[1].Initiative, a.Workers[3].Records[0].Initiative = "03", "03"
	if err := a.Check(); err != nil {
		t.Errorf("unknown under the user company's initiative: %v", err)
	}
	// One record of the training at the employer's initiative, the last one, asks for all of it.
	a.Workers[3].Records[0].Initiative = "01"
	err := a.Check()
	want := []string{"Trainings[1].Area", "Trainings[1].Modality", "Trainings[1].Provider", "Trainings[1].Level", "Workers[3].Records[0].Certificate"}
	if got := fields(t, err); !reflect.DeepEqual(got, want) {
		t.Errorf("unknown under the employer's initiative: problems %q, want %q", got, want)
	}
	for _, want := range []string{
		"Trainings[1].Area: is 999, the code for unknown: Workers[3].Records[0] is at the employer's initiative (01), which asks for an answer",
		"Trainings[1].Level: is 99, the code for unknown: Workers[3].Records[0] is at the employer's initiative (01), which asks for an answer",
		"Workers[3].Records[0].Certificate: is 99, the code for unknown: the record is at the employer's initiative (01), which asks for an answer",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %v\nlacks %q", err, want)
		}
	}
	// Each field alone, in the training Maria attended at the employer's initiative.
	for field, set := range map[string]func(a *AnexoC){
		"Trainings[0].Area":                 func(a *AnexoC) { a.Trainings[0].Area = "999" },
		"Trainings[0].Modality":             func(a *AnexoC) { a.Trainings[0].Modality = "99" },
		"Trainings[0].Provider":             func(a *AnexoC) { a.Trainings[0].Provider = "99" },
		"Trainings[0].Level":                func(a *AnexoC) { a.Trainings[0].Level = "99" },
		"Workers[0].Records[0].Certificate": func(a *AnexoC) { a.Workers[0].Records[0].Certificate = "99" },
	} {
		a := annex()
		set(&a)
		if got := fields(t, a.Check()); !reflect.DeepEqual(got, []string{field}) {
			t.Errorf("%s unknown: problems %q", field, got)
		}
	}
	// The other training's unknown is no one's problem: a training is asked by its own records.
	a = annex()
	a.Workers[3].Records[0].Training, a.Trainings[1].Level = 1, "99"
	if err := a.Check(); err != nil {
		t.Errorf("unknown in a training no one attended at the employer's initiative: %v", err)
	}
	// Two records of a training at the employer's initiative: the first is the one named.
	a = annex()
	a.Workers[0].Records[1].Initiative, a.Trainings[1].Provider = "01", "99"
	if err := a.Check(); err == nil || !strings.HasPrefix(err.Error(), "Trainings[1].Provider: is 99, the code for unknown: Workers[0].Records[1] is") {
		t.Errorf("two records at the employer's initiative: %v", err)
	}
	// A code that is another table's unknown is a code like any other: 99 is no area.
	a = annex()
	a.Trainings[0].Area = "99"
	if err := a.Check(); err == nil || err.Error() != "Trainings[0].Area: is not in the table RU_AREAFORM" {
		t.Errorf("99 as an area: %v", err)
	}
}

func TestWriteWritesNothingWhenSomethingIsWrong(t *testing.T) {
	var b bytes.Buffer
	for name, tc := range map[string]struct {
		change func(a *AnexoC)
		want   []string
	}{
		"a wrong check digit":         {func(a *AnexoC) { a.Workers[2].NISS = "12345678903" }, []string{"Workers[2].NISS"}},
		"a code its table lacks":      {func(a *AnexoC) { a.Trainings[1].Modality = "10" }, []string{"Trainings[1].Modality"}},
		"unknown, for the employer's": {func(a *AnexoC) { a.Trainings[0].Level = "99" }, []string{"Trainings[0].Level"}},
	} {
		a := annex()
		tc.change(&a)
		if got := fields(t, Write(&b, a)); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: problems %q", name, got)
		}
	}
	if b.Len() != 0 {
		t.Errorf("wrote %d bytes", b.Len())
	}
}

func TestProblemsSayWhatIsWrong(t *testing.T) {
	a := annex()
	a.Year, a.Trainings[0].Hours, a.Workers[1].Situation, a.Workers[3].Records[0].Training = 2024, 2000, "01", 7
	a.Trainings[1].Level, a.Trainings[1].Area = "", "86\t2"
	a.Workers[1].Records = a.Workers[0].Records
	err := a.Check()
	for _, want := range []string{
		"Year: is 2024: this version of the package writes the annex of 2025",
		"Trainings[0].Hours: is 2000: an action lasts 1 to 1760 hours",
		"Trainings[1].Area: has a character a file cannot hold",
		"Trainings[1].Level: is required",
		"Workers[1].Situation: repeats the situation of Workers[0], the same worker",
		"Workers[3].Records[0].Training: is 7, and the annex lists 2: trainings are counted from 1",
	} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("error %v\nlacks %q", err, want)
		}
	}
}

// Every text and every attribute is escaped, so no value changes the file's structure.
func TestDocEscapesTextsAndAttributes(t *testing.T) {
	var d doc
	d.open("a", "k", `"<&>'`)
	d.leaf("b", `</b><c k="v">&`, "k", `x" y="z`)
	d.shut("a")
	want := "<a k=\"&#34;&lt;&amp;&gt;&#39;\">\n <b k=\"x&#34; y=&#34;z\">&lt;/b&gt;&lt;c k=&#34;v&#34;&gt;&amp;</b>\n</a>\n"
	if got := d.b.String(); got != want {
		t.Errorf("wrote %q, want %q", got, want)
	}
}
