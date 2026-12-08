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
		Year:        2025, Entity: 100001, Name: "Exemplo, Lda.", HadWorkers: true, CAE: "62010",
		Trainings: []ru.Training{{Area: "481", Modality: "06", Hours: 2000, Provider: "02", Level: "04"}},
		Workers: []ru.Worker{{Scheme: "1", NISS: "11234567893", Name: "Ana Exemplo Teste", Situation: "01",
			Records: []ru.Record{{Training: 2, Initiative: "01", Schedule: "01", Certificate: "02"}}}},
	}
	var file bytes.Buffer
	err := ru.Write(&file, annex, nil)
	var problems ru.Problems
	if errors.As(err, &problems) {
		for _, p := range problems {
			fmt.Println(p.Field, p.Message)
		}
	}
	fmt.Println(file.Len(), "bytes written")
	// Output:
	// Trainings[0].Hours is 2000: an action lasts 1 to 1760 hours
	// Workers[0].NISS is not a worker's NISS, which the scheme 1 asks for: eleven digits, the first 1, the last a check digit
	// Workers[0].Records[0].Training is 2, and the annex lists 1: trainings are counted from 1
	// Workers[0].Records[0].Periods is required: one or more
	// 0 bytes written
}
