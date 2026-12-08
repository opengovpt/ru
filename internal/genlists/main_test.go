package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"
)

// sheets is a made-up workbook of codes: for each sheet its rows, and for each row its cells from column A.
func sheets() map[string][][]string {
	table := func(title string, codes ...string) [][]string {
		rows := [][]string{{"", "", "", "(Ano de Referência 2025)"}, {"", title}, {"", "Código", "Designação", "Observações"}}
		for i := 0; i < len(codes); i += 2 {
			rows = append(rows, []string{"", codes[i], codes[i+1], "Uma nota"})
		}
		return rows
	}
	return map[string][][]string{
		"INDICE":                  {{"Tabela Nº 04 - Atividades"}, {"Tabela Nº 30 - Áreas"}},
		"CAE_Rev4":                table("TABELA Nº 04 - CLASSIFICAÇÃO DAS ATIVIDADES\n(CAE Rev.4)", "01111", " Cultura  de\nexemplo ", "99000", "Outra atividade"),
		"Regime_Reforma_Aplicado": table("TABELA Nº 11 - REGIME", "1", "Um regime", "8", "Outro regime"),
		"Situação_Freq._Formação": table("TABELA Nº 28 - SITUAÇÃO", "01", "Frequentou"),
		"Periodo_Formação":        table("TABELA Nº 29 - PERÍODO", "01", "No ano"),
		"Area_Educ-Form. Acção": {
			{"", "", "", "(Ano de Referência 2025)"},
			{"", "TABELA Nº 30 - ÁREA DE EDUCAÇÃO/FORMAÇÃO"},
			{"", "Grandes grupos", "Áreas de estudo", "Áreas de educação e formação"},
			{"", "Programas gerais", "Programas de base", "010 - Programas de base"},
			{"", "", "Alfabetização", "080 – Alfabetização"},
			{"", "Artes", "Artes"},
			{"", "", "", "211 - Belas Artes - e outras "},
		},
		"Modalidade_de_Formação":         table("TABELA Nº 31 - MODALIDADE", "01", "Um curso", "99", "Desconhecida"),
		"Iniciativa_da_Formação":         table("TABELA Nº 32 - INICIATIVA", "01", "Do empregador"),
		"Horário_da_Formação":            table("TABELA Nº 33 - HORÁRIO", "01", "Laboral"),
		"Entidade_Formadora":             table("TABELA Nº 34  - ENTIDADE", "01", "A empresa"),
		"Tipo_Certificado_Diploma":       table("TABELA Nº 35 - CERTIFICADO", "01", "Um diploma"),
		"Nível_Qualificação_da_Formação": table("TABELA Nº 36 - NÍVEL", "01", "Nível 1"),
	}
}

// parts are the files of the workbook that holds the sheets, in name order. A cell of digits that does not
// start with 0 is a number, as Excel keeps it. Every other is a text: one the cells share, or, with own, one
// each cell keeps for itself.
func parts(sheets map[string][][]string, own bool) map[string]string {
	var names []string
	for name := range sheets {
		names = append(names, name)
	}
	sort.Strings(names)
	files, shared, at := map[string]string{}, []string{}, map[string]int{}
	book, rels := `<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets>`, `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`
	for i, name := range names {
		book += fmt.Sprintf(`<sheet name="%s" sheetId="%d" r:id="rId%d"/>`, name, i+1, i+1)
		rels += fmt.Sprintf(`<Relationship Id="rId%d" Target="worksheets/sheet%d.xml"/>`, i+1, i+1)
		sheet := `<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>`
		for r, row := range sheets[name] {
			sheet += fmt.Sprintf(`<row r="%d">`, r+1)
			for c, cell := range row {
				ref := fmt.Sprintf("%c%d", 'A'+c, r+1)
				switch {
				case cell == "":
				case strings.Trim(cell, "0123456789") == "" && cell[0] != '0':
					sheet += fmt.Sprintf(`<c r="%s"><v>%s</v></c>`, ref, cell)
				case own:
					sheet += fmt.Sprintf(`<c r="%s" t="str"><v>%s</v></c>`, ref, cell)
				default:
					if _, ok := at[cell]; !ok {
						at[cell], shared = len(shared), append(shared, cell)
					}
					sheet += fmt.Sprintf(`<c r="%s" t="s"><v>%d</v></c>`, ref, at[cell])
				}
			}
			sheet += `</row>`
		}
		files[fmt.Sprintf("xl/worksheets/sheet%d.xml", i+1)] = sheet + `</sheetData></worksheet>`
	}
	sst := `<sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">`
	for i, s := range shared {
		if i%2 == 0 {
			sst += `<si><t xml:space="preserve">` + s + `</t></si>`
		} else { // a text in two runs, as Excel keeps one with two formats
			r := []rune(s)
			sst += `<si><r><t xml:space="preserve">` + string(r[:1]) + `</t></r><r><t xml:space="preserve">` + string(r[1:]) + `</t></r></si>`
		}
	}
	files["xl/workbook.xml"], files["xl/_rels/workbook.xml.rels"] = book+`</sheets></workbook>`, rels+`</Relationships>`
	if !own {
		files["xl/sharedStrings.xml"] = sst + `</sst>`
	}
	return files
}

func pack(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for name, text := range files {
		f, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		f.Write([]byte(text))
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestGenerateWritesEachTableAsAList(t *testing.T) {
	for _, own := range []bool{false, true} {
		raw := pack(t, parts(sheets(), own))
		src, err := generate(raw)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{
			"// Code generated by internal/genlists from the Relatório Único's workbook of codes; DO NOT EDIT.\n\npackage ru\n",
			fmt.Sprintf("is\n// %x.\nconst listsYear = 2025\n", sha256.Sum256(raw)),
			"// CAE are the Relatório Único's table 04, the CAE Rev.4 at its five digits: an employer's main activity.\n" +
				"var CAE = []Code{\n\t{\"01111\", \"Cultura de exemplo\"},\n\t{\"99000\", \"Outra atividade\"},\n}\n",
			"var Schemes = []Code{\n\t{\"1\", \"Um regime\"},\n\t{\"8\", \"Outro regime\"},\n}\n",
			"var Areas = []Code{\n\t{\"010\", \"Programas de base\"},\n\t{\"080\", \"Alfabetização\"},\n\t{\"211\", \"Belas Artes - e outras\"},\n}\n",
			"var Modalities = []Code{\n\t{\"01\", \"Um curso\"},\n\t{\"99\", \"Desconhecida\"},\n}\n",
			"var Levels = []Code{\n\t{\"01\", \"Nível 1\"},\n}\n",
		} {
			if !strings.Contains(string(src), want) {
				t.Errorf("texts of the cells' own %v: wrote\n%s\nwithout\n%s", own, src, want)
			}
		}
		if n := strings.Count(string(src), "\nvar "); n != len(tables) {
			t.Errorf("wrote %d lists, want %d", n, len(tables))
		}
	}
}

func TestGenerateRefusesAWorkbookThatIsNotTheOneItKnows(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(s map[string][][]string)
		want   string
	}{
		"a sheet missing": {func(s map[string][][]string) { delete(s, "Horário_da_Formação") }, `no sheet "Horário_da_Formação"`},
		"another table in a sheet": {func(s map[string][][]string) {
			s["Nível_Qualificação_da_Formação"][1][1] = "TABELA Nº 21 - NÍVEL"
		}, "not table 36"},
		"a table number that starts the same": {func(s map[string][][]string) { s["CAE_Rev4"][1][1] = "TABELA Nº 045 - OUTRA" }, "not table 04"},
		"a sheet with no year":                {func(s map[string][][]string) { s["Periodo_Formação"][0][3] = "" }, `"Periodo_Formação" states no reference year`},
		"the first sheet with no year":        {func(s map[string][][]string) { s["CAE_Rev4"][0][3] = "" }, `"CAE_Rev4" states no reference year`},
		"a sheet of another year":             {func(s map[string][][]string) { s["Entidade_Formadora"][0][3] = "(Ano de Referência 2024)" }, "reference year 2024, and the ones before it of 2025"},
		"a sheet with no codes":               {func(s map[string][][]string) { s["Iniciativa_da_Formação"] = s["Iniciativa_da_Formação"][:3] }, "has no codes"},
		"a code twice":                        {func(s map[string][][]string) { s["Modalidade_de_Formação"][4][1] = "01" }, `"01" comes twice`},
		"an area twice":                       {func(s map[string][][]string) { s["Area_Educ-Form. Acção"][6][3] = "010 - Outra vez" }, `"010" comes twice`},
		"a code with no name":                 {func(s map[string][][]string) { s["Regime_Reforma_Aplicado"][4][2] = " " }, `"8" has no name`},
		"a code at the row's end":             {func(s map[string][][]string) { s["Regime_Reforma_Aplicado"][4] = []string{"", "8"} }, `"8" has no name`},
		"a note where a code goes":            {func(s map[string][][]string) { s["Tipo_Certificado_Diploma"][3][1] = "Ver a nota" }, `"Ver a nota" has a blank`},
	} {
		s := sheets()
		tc.change(s)
		src, err := generate(pack(t, parts(s, false)))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: error %v, want one with %q", name, err, tc.want)
		}
		if src != nil {
			t.Errorf("%s: wrote %d bytes with the error", name, len(src))
		}
	}
	if _, err := generate([]byte("nada")); err == nil || !strings.Contains(err.Error(), "not a workbook") {
		t.Errorf("a file that is no workbook: %v", err)
	}
	for name, tc := range map[string]struct{ old, new, want string }{
		"a cell of a text the workbook lacks": {`t="s"><v>0</v>`, `t="s"><v>999</v>`, `no shared text "999"`},
		"a cell of a text before the first":   {`t="s"><v>0</v>`, `t="s"><v>-1</v>`, `no shared text "-1"`},
		"a cell that is nowhere":              {`<c r="D1" `, `<c `, "does not say where it is"},
	} {
		files := parts(sheets(), false)
		const sheet = "xl/worksheets/sheet2.xml" // CAE_Rev4, the second by name
		if !strings.Contains(files[sheet], tc.old) {
			t.Fatalf("%s: the made-up sheet has no %s", name, tc.old)
		}
		files[sheet] = strings.Replace(files[sheet], tc.old, tc.new, 1)
		if _, err := generate(pack(t, files)); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: error %v, want one with %q", name, err, tc.want)
		}
	}
}

// With RU_TABLES, the Relatório Único's own workbook, lists_gen.go must be what the workbook gives.
func TestTheListsAreTheWorkbooks(t *testing.T) {
	file := os.Getenv("RU_TABLES")
	if file == "" {
		t.Skip("RU_TABLES is not set: the Relatório Único's workbook of codes is not in this repository")
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	want, err := generate(raw)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile("../../lists_gen.go")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("lists_gen.go is not what %s gives: run go run ./internal/genlists -tables FILE -o lists_gen.go", file)
	}
}
