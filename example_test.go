package ru_test

import (
	"bytes"
	"errors"
	"fmt"

	"github.com/opengovpt/ru"
)

// Every problem is reported at once, and nothing is written.
func ExampleWrite() {
	annex := ru.AnexoC{
		Application: ru.Application{Name: "folha-exemplo", Version: "1.0", Company: "Exemplo, Lda."},
		Year:        2025, Entity: 100001, Name: "Exemplo, Lda.", HadWorkers: true,
		CAE:       "62010", // of the CAE Rev.3: the Rev.4 calls it 62100
		Trainings: []ru.Training{{Area: "481", Modality: "08", Hours: 2000, Provider: "07", Level: "99"}},
		Workers: []ru.Worker{{Scheme: "1", NISS: "11234567893", Name: "Ana Exemplo Teste", Situation: "01",
			Records: []ru.Record{{Training: 1, Initiative: "01", Schedule: "01", Certificate: "03"}}}},
	}
	var file bytes.Buffer
	err := ru.Write(&file, annex)
	var problems ru.Problems
	if errors.As(err, &problems) {
		for _, p := range problems {
			fmt.Println(p.Field, p.Message)
		}
	}
	fmt.Println(file.Len(), "bytes written")
	// Output:
	// CAE is not in the table RU_CAE_5DIG
	// Trainings[0].Hours is 2000: an action lasts 1 to 1760 hours
	// Trainings[0].Level is 99, the code for unknown: Workers[0].Records[0] is at the employer's initiative (01), which asks for an answer
	// Workers[0].NISS is not a worker's NISS, which the scheme 1 asks for: eleven digits, the first 1, the last a check digit
	// Workers[0].Records[0].Periods is required: one or more
	// 0 bytes written
}

// Each table is a list, and Find names a code.
func ExampleFind() {
	modality, _ := ru.Find(ru.Modalities, "08")
	fmt.Println(modality.Name)
	fmt.Println(len(ru.CAE), "activities,", len(ru.Areas), "areas")
	// Output:
	// Outras ações de formação contínua não inseridas no Catálogo Nacional de Qualificações
	// 915 activities, 97 areas
}
