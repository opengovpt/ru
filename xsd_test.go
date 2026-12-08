package ru

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The Relatório Único's schemas are not in this repository. With RU_XSD set to the folder that holds the
// dossier's (relatorio-rfc-3.2.14.xsd and the two it imports), xmllint validates what Write writes against
// them, and must refuse the same files once they are broken.
func TestTheSchemasTakeWhatWriteWrites(t *testing.T) {
	dir := os.Getenv("RU_XSD")
	if dir == "" {
		t.Skip("RU_XSD is not set to the folder of the Relatório Único's schemas")
	}
	schema := filepath.Join(dir, "relatorio-rfc-3.2.14.xsd")
	if _, err := os.Stat(schema); err != nil {
		t.Fatal(err)
	}
	valid := func(doc string) (bool, string) {
		path := filepath.Join(t.TempDir(), "anexo-c.xml")
		if err := os.WriteFile(path, []byte(doc), 0o600); err != nil {
			t.Fatal(err)
		}
		out, err := exec.Command("xmllint", "--noout", "--nonet", "--schema", schema, path).CombinedOutput()
		if _, ran := err.(*exec.ExitError); err != nil && !ran {
			t.Fatal(err)
		}
		return err == nil, string(out)
	}

	edges := annex()
	edges.Name, edges.Entity = strings.Repeat("ã", 70), 9007199254740993
	edges.Trainings[0].Hours, edges.Trainings[1].Hours = 1, 1760
	edges.Workers[2].Name, edges.Workers[3].NISS, edges.Workers[3].Name = "Rui", strings.Repeat("7", 20), `<"Aspas" & 'plicas'> `
	nobody := annex()
	nobody.Trainings, nobody.Workers = nil, nobody.Workers[1:3]
	for name, a := range map[string]AnexoC{"an annex": annex(), "an annex that answers no": none(), "the edges": edges, "yes, and no one attended": nobody} {
		var b bytes.Buffer
		if err := Write(&b, a); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if ok, out := valid(b.String()); !ok {
			t.Errorf("%s: the schemas refuse it:\n%s", name, out)
		}
	}

	for name, broken := range map[string]string{
		"a name of 71 characters":                        strings.Replace(file, "<nome_entidade>", "<nome_entidade>"+strings.Repeat("ã", 60), 1),
		"an answer that is not S or N":                   strings.Replace(file, ">S<", ">X<", 1),
		"10000 hours":                                    strings.Replace(file, ">35<", ">10000<", 1),
		"a code without its table":                       strings.Replace(file, ` tbl="RU_MODAL"`, "", 1),
		"a code under another table":                     strings.Replace(file, `"RU_MODAL"`, `"RU_AREAFORM"`, 1),
		"a record without a period":                      strings.Replace(file, `<periodo_ref tbl="RU_PEDREF">03</periodo_ref>`, "", 1),
		"no worker's name":                               strings.Replace(file, "<nome>Rui Exemplo Teste</nome>", "<nome></nome>", 1),
		"a number of 21 characters":                      strings.Replace(file, "CGA 000123", strings.Repeat("7", 21), 1),
		"another structure":                              strings.Replace(file, `"1.2.14"`, `"1.2.13"`, 1),
		"no application":                                 strings.Replace(file, "<ru:versao>1.0</ru:versao>", "", 1),
		"the annex's elements in the report's namespace": strings.Replace(file, "sguri/ru/anexo_rfc", "sguri/ru", 1),
	} {
		if broken == file {
			t.Fatalf("%s: nothing was broken", name)
		}
		if ok, _ := valid(broken); ok {
			t.Errorf("%s: the schemas take it", name)
		}
	}
}
