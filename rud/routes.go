package main

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/opengovpt/ru"
)

type tableEntry struct {
	Table string
	Codes func() []ru.Code
}

var codeTables = map[string]tableEntry{
	"cae":          {ru.TableCAE, func() []ru.Code { return ru.CAE }},
	"schemes":      {ru.TableSchemes, func() []ru.Code { return ru.Schemes }},
	"situations":   {ru.TableSituations, func() []ru.Code { return ru.Situations }},
	"periods":      {ru.TablePeriods, func() []ru.Code { return ru.Periods }},
	"areas":        {ru.TableAreas, func() []ru.Code { return ru.Areas }},
	"modalities":   {ru.TableModalities, func() []ru.Code { return ru.Modalities }},
	"initiatives":  {ru.TableInitiatives, func() []ru.Code { return ru.Initiatives }},
	"schedules":    {ru.TableSchedules, func() []ru.Code { return ru.Schedules }},
	"providers":    {ru.TableProviders, func() []ru.Code { return ru.Providers }},
	"certificates": {ru.TableCertificates, func() []ru.Code { return ru.Certificates }},
	"levels":       {ru.TableLevels, func() []ru.Code { return ru.Levels }},
}

// JSON DTOs for Relatório Único Anexo C.

type ApplicationDTO struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Company string `json:"company"`
}

type TrainingDTO struct {
	Area     string `json:"area" doc:"CNAEF area code (table areas)."`
	Modality string `json:"modality" doc:"Training modality code (table modalities)."`
	Hours    int    `json:"hours" doc:"Duration in hours (1..1760)."`
	Provider string `json:"provider" doc:"Training provider type code (table providers)."`
	Level    string `json:"level" doc:"Qualification level code (table levels)."`
}

type RecordDTO struct {
	Training    int      `json:"training" doc:"1-based index into trainings."`
	Initiative  string   `json:"initiative" doc:"Training initiative code (table initiatives)."`
	Schedule    string   `json:"schedule" doc:"Schedule code (table schedules)."`
	Certificate string   `json:"certificate" doc:"Certificate/diploma code (table certificates)."`
	Periods     []string `json:"periods" doc:"One or more reference period codes (table periods)."`
}

type WorkerDTO struct {
	Scheme    string      `json:"scheme" doc:"Pension scheme code (table schemes; '1' is Segurança Social)."`
	NISS      string      `json:"niss" doc:"11-digit worker NISS under scheme '1', or up to 20 chars under other schemes."`
	Name      string      `json:"name" doc:"Worker name (3..70 characters)."`
	Situation string      `json:"situation" doc:"Training attendance situation code (table situations; '01' attended)."`
	Records   []RecordDTO `json:"records,omitempty" doc:"Attended trainings (required for situation '01', forbidden otherwise)."`
}

type AnexoCDTO struct {
	Application ApplicationDTO `json:"application"`
	Year        int            `json:"year" doc:"Reference year (2025)."`
	Entity      int64          `json:"entity" doc:"Employer entity ID from Sistema de Unidades Locais."`
	Name        string         `json:"name" doc:"Employer legal name (1..70 characters)."`
	HadWorkers  bool           `json:"hadWorkers" doc:"Question I.1: whether the employer had workers in the reference year."`
	CAE         string         `json:"cae,omitempty" doc:"5-digit CAE Rev.4 code (required when hadWorkers is true)."`
	Trainings   []TrainingDTO  `json:"trainings,omitempty"`
	Workers     []WorkerDTO    `json:"workers,omitempty"`
}

type ProblemDTO struct {
	Field   string `json:"field" doc:"JSON property path of the invalid field (e.g. workers[0].niss)."`
	Message string `json:"message"`
}

type AreaHours struct {
	Code              string `json:"code"`
	Name              string `json:"name"`
	Actions           int    `json:"actions" doc:"Number of distinct training actions in this CNAEF area."`
	ActionHours       int    `json:"actionHours" doc:"Sum of training action durations (hours) in this area."`
	AttendanceRecords int    `json:"attendanceRecords" doc:"Number of worker attendance records referencing actions in this area."`
	DistinctWorkers   int    `json:"distinctWorkers" doc:"Number of distinct workers (by normalized non-empty NISS) attending actions in this area."`
	ParticipantHours  int    `json:"participantHours" doc:"Sum of trainee-hours (action duration summed across each attendance record) in this area."`
}

type AnexoCSummary struct {
	Valid                 bool           `json:"valid" doc:"Whether the parsed Anexo C passes ru.AnexoC.Check()."`
	Year                  int            `json:"year"`
	Entity                int64          `json:"entity"`
	Name                  string         `json:"name"`
	HadWorkers            bool           `json:"hadWorkers"`
	CAE                   string         `json:"cae,omitempty"`
	TrainingActions       int            `json:"trainingActions" doc:"Number of training actions declared."`
	TotalActionHours      int            `json:"totalActionHours" doc:"Sum of action durations (hours) across all declared training actions."`
	WorkerRows            int            `json:"workerRows" doc:"Number of worker entries (one worker may appear in multiple situations)."`
	DistinctWorkers       int            `json:"distinctWorkers" doc:"Number of distinct workers by normalized non-empty NISS."`
	AttendanceRecords     int            `json:"attendanceRecords" doc:"Total worker training attendance records."`
	TotalParticipantHours int            `json:"totalParticipantHours" doc:"Total trainee-hours (action duration summed across each attendance record)."`
	BySituation           map[string]int `json:"bySituation"`
	ByArea                []AreaHours    `json:"byArea"`
}

// jsonFieldPath maps ru.Problem Go struct paths (e.g. "Workers[0].NISS", "HadWorkers", "CAE")
// to the JSON DTO field names used by rud's OpenAPI and MCP schemas (e.g. "workers[0].niss", "hadWorkers", "cae").
var ruFieldMap = map[string]string{
	"Application": "application",
	"Name":        "name",
	"Version":     "version",
	"Company":     "company",
	"Year":        "year",
	"Entity":      "entity",
	"HadWorkers":  "hadWorkers",
	"CAE":         "cae",
	"Trainings":   "trainings",
	"Area":        "area",
	"Modality":    "modality",
	"Hours":       "hours",
	"Provider":    "provider",
	"Level":       "level",
	"Workers":     "workers",
	"Scheme":      "scheme",
	"NISS":        "niss",
	"Situation":   "situation",
	"Records":     "records",
	"Training":    "training",
	"Initiative":  "initiative",
	"Schedule":    "schedule",
	"Certificate": "certificate",
	"Periods":     "periods",
}

func jsonFieldPath(field string) string {
	if field == "" {
		return ""
	}
	parts := strings.Split(field, ".")
	for i, seg := range parts {
		name, idx := seg, ""
		if b := strings.IndexByte(seg, '['); b >= 0 {
			name, idx = seg[:b], seg[b:]
		}
		if mapped, ok := ruFieldMap[name]; ok {
			parts[i] = mapped + idx
		} else if len(name) > 0 {
			parts[i] = strings.ToLower(name[:1]) + name[1:] + idx
		}
	}
	return strings.Join(parts, ".")
}

func (d AnexoCDTO) toRU() ru.AnexoC {
	a := ru.AnexoC{
		Application: ru.Application{Name: d.Application.Name, Version: d.Application.Version, Company: d.Application.Company},
		Year:        d.Year,
		Entity:      d.Entity,
		Name:        d.Name,
		HadWorkers:  d.HadWorkers,
		CAE:         d.CAE,
	}
	if len(d.Trainings) > 0 {
		a.Trainings = make([]ru.Training, len(d.Trainings))
		for i, t := range d.Trainings {
			a.Trainings[i] = ru.Training{Area: t.Area, Modality: t.Modality, Hours: t.Hours, Provider: t.Provider, Level: t.Level}
		}
	}
	if len(d.Workers) > 0 {
		a.Workers = make([]ru.Worker, len(d.Workers))
		for i, w := range d.Workers {
			rw := ru.Worker{Scheme: w.Scheme, NISS: w.NISS, Name: w.Name, Situation: w.Situation}
			if len(w.Records) > 0 {
				rw.Records = make([]ru.Record, len(w.Records))
				for j, r := range w.Records {
					rw.Records[j] = ru.Record{
						Training: r.Training, Initiative: r.Initiative, Schedule: r.Schedule,
						Certificate: r.Certificate, Periods: append([]string{}, r.Periods...),
					}
				}
			}
			a.Workers[i] = rw
		}
	}
	return a
}

func fromRU(a ru.AnexoC) AnexoCDTO {
	d := AnexoCDTO{
		Application: ApplicationDTO{Name: a.Application.Name, Version: a.Application.Version, Company: a.Application.Company},
		Year:        a.Year,
		Entity:      a.Entity,
		Name:        a.Name,
		HadWorkers:  a.HadWorkers,
		CAE:         a.CAE,
		Trainings:   make([]TrainingDTO, len(a.Trainings)),
		Workers:     make([]WorkerDTO, len(a.Workers)),
	}
	for i, t := range a.Trainings {
		d.Trainings[i] = TrainingDTO{Area: t.Area, Modality: t.Modality, Hours: t.Hours, Provider: t.Provider, Level: t.Level}
	}
	for i, w := range a.Workers {
		wd := WorkerDTO{Scheme: w.Scheme, NISS: w.NISS, Name: w.Name, Situation: w.Situation}
		if len(w.Records) > 0 {
			wd.Records = make([]RecordDTO, len(w.Records))
			for j, r := range w.Records {
				// Always emit a non-nil JSON array for periods to conform with the OpenAPI/MCP outputSchema.
				periods := make([]string, len(r.Periods))
				copy(periods, r.Periods)
				wd.Records[j] = RecordDTO{
					Training: r.Training, Initiative: r.Initiative, Schedule: r.Schedule,
					Certificate: r.Certificate, Periods: periods,
				}
			}
		}
		d.Workers[i] = wd
	}
	return d
}

func summarizeAnexoC(a ru.AnexoC) AnexoCSummary {
	s := AnexoCSummary{
		Valid:           a.Check() == nil,
		Year:            a.Year,
		Entity:          a.Entity,
		Name:            a.Name,
		HadWorkers:      a.HadWorkers,
		CAE:             a.CAE,
		TrainingActions: len(a.Trainings),
		WorkerRows:      len(a.Workers),
		BySituation:     map[string]int{},
		ByArea:          []AreaHours{},
	}
	distinct := map[string]bool{}
	areaMap := map[string]*AreaHours{}
	areaWorkers := map[string]map[string]bool{}

	for _, t := range a.Trainings {
		s.TotalActionHours += t.Hours
		ah := areaMap[t.Area]
		if ah == nil {
			name := ""
			if c, ok := ru.Find(ru.Areas, t.Area); ok {
				name = c.Name
			}
			ah = &AreaHours{Code: t.Area, Name: name}
			areaMap[t.Area] = ah
			areaWorkers[t.Area] = map[string]bool{}
		}
		ah.Actions++
		ah.ActionHours += t.Hours
	}
	for _, w := range a.Workers {
		niss := strings.TrimSpace(w.NISS)
		if niss != "" {
			distinct[niss] = true
		}
		s.BySituation[w.Situation]++
		for _, r := range w.Records {
			s.AttendanceRecords++
			if r.Training >= 1 && r.Training <= len(a.Trainings) {
				t := a.Trainings[r.Training-1]
				s.TotalParticipantHours += t.Hours
				if ah := areaMap[t.Area]; ah != nil {
					ah.AttendanceRecords++
					ah.ParticipantHours += t.Hours
					if niss != "" {
						areaWorkers[t.Area][niss] = true
					}
				}
			}
		}
	}
	s.DistinctWorkers = len(distinct)
	for code, ah := range areaMap {
		ah.DistinctWorkers = len(areaWorkers[code])
		s.ByArea = append(s.ByArea, *ah)
	}
	slices.SortFunc(s.ByArea, func(x, y AreaHours) int { return strings.Compare(x.Code, y.Code) })
	return s
}

func problemsToDTO(err error) []ProblemDTO {
	if err == nil {
		return []ProblemDTO{}
	}
	var ps ru.Problems
	if errors.As(err, &ps) {
		out := make([]ProblemDTO, len(ps))
		for i, p := range ps {
			out[i] = ProblemDTO{Field: jsonFieldPath(p.Field), Message: p.Message}
		}
		return out
	}
	return []ProblemDTO{{Message: "Anexo C validation failed"}}
}

func (s *service) registerRoutes() {
	listTags := []string{"Lists"}
	toolTags := []string{"Tools"}
	anexoTags := []string{"Anexo C"}

	type listItem struct {
		Name  string `json:"name"`
		Table string `json:"table"`
		Count int    `json:"count"`
	}
	type listNamesOut struct {
		Body struct {
			ReferenceYear int        `json:"referenceYear"`
			Lists         []listItem `json:"lists"`
		}
	}
	add(s, huma.Operation{
		OperationID: "list-codes",
		Method:      http.MethodGet,
		Path:        "/v1/lists",
		Tags:        listTags,
		Summary:     "List Relatório Único Anexo C code tables",
		Description: "Returns all 11 official code tables for Relatório Único Anexo C (reference year 2025) and their sizes.",
	}, func(ctx context.Context, _ *struct{}) (*listNamesOut, error) {
		names := make([]string, 0, len(codeTables))
		for k := range codeTables {
			names = append(names, k)
		}
		slices.Sort(names)
		out := &listNamesOut{}
		out.Body.ReferenceYear = ru.ReferenceYear
		out.Body.Lists = make([]listItem, len(names))
		for i, n := range names {
			te := codeTables[n]
			out.Body.Lists[i] = listItem{Name: n, Table: te.Table, Count: len(te.Codes())}
		}
		return out, nil
	})

	type getListIn struct {
		Name string `path:"name" json:"name" doc:"Table name from list-codes (e.g. cae, areas, modalities, situations)."`
		Q    string `query:"q" json:"q,omitempty" doc:"Optional case-insensitive substring filter on code or name."`
	}
	type getListOut struct {
		Body struct {
			Name  string    `json:"name"`
			Table string    `json:"table"`
			Codes []ru.Code `json:"codes"`
		}
	}
	add(s, huma.Operation{
		OperationID: "get-list",
		Method:      http.MethodGet,
		Path:        "/v1/lists/{name}",
		Tags:        listTags,
		Summary:     "Get or search one Relatório Único code table",
		Description: "Returns entries from one official Relatório Único Anexo C code table, optionally filtered by substring q.",
	}, func(ctx context.Context, in *getListIn) (*getListOut, error) {
		te, ok := codeTables[in.Name]
		if !ok {
			return nil, huma.Error404NotFound("unknown code list name; call list-codes to see valid names")
		}
		src := te.Codes()
		q := strings.ToLower(strings.TrimSpace(in.Q))
		codes := make([]ru.Code, 0, len(src))
		for _, c := range src {
			if q == "" || strings.Contains(strings.ToLower(c.Code), q) || strings.Contains(strings.ToLower(c.Name), q) {
				codes = append(codes, c)
			}
		}
		out := &getListOut{}
		out.Body.Name = in.Name
		out.Body.Table = te.Table
		out.Body.Codes = codes
		return out, nil
	})

	type validateNISSIn struct {
		Body struct {
			NISS string `json:"niss" doc:"11-digit Portuguese Segurança Social number (NISS) to validate."`
		}
	}
	type validateNISSOut struct {
		Body struct {
			Valid bool   `json:"valid"`
			Kind  string `json:"kind,omitempty" enum:"worker,legal_person" doc:"worker (starts with 1, natural person) or legal_person (starts with 2, pessoa coletiva), when valid."`
		}
	}
	add(s, huma.Operation{
		OperationID: "validate-niss",
		Method:      http.MethodPost,
		Path:        "/v1/tools/niss/validate",
		Tags:        toolTags,
		Summary:     "Validate a Portuguese Segurança Social NISS",
		Description: "Checks length, prefix (1=worker/natural person, 2=legal person) and check digit for a Portuguese NISS.",
	}, func(ctx context.Context, in *validateNISSIn) (*validateNISSOut, error) {
		out := &validateNISSOut{}
		if ru.ValidNISS(in.Body.NISS) {
			out.Body.Valid = true
			if in.Body.NISS[0] == '1' {
				out.Body.Kind = "worker"
			} else {
				out.Body.Kind = "legal_person"
			}
		}
		return out, nil
	})

	type xmlIn struct {
		Body struct {
			XML string `json:"xml" doc:"Relatório Único Anexo C XML document."`
		}
	}
	type validateAnexoIn struct {
		Body AnexoCDTO
	}
	type validateAnexoOut struct {
		Body struct {
			Valid    bool         `json:"valid"`
			Problems []ProblemDTO `json:"problems"`
		}
	}
	add(s, huma.Operation{
		OperationID: "validate-anexoc",
		Method:      http.MethodPost,
		Path:        "/v1/anexoc/validate",
		Tags:        anexoTags,
		Summary:     "Validate an Anexo C payload against RU 2025 rules",
		Description: "Checks all Relatório Único 2025 schema, workbook and test-service rules and lists every problem using JSON field paths.",
	}, func(ctx context.Context, in *validateAnexoIn) (*validateAnexoOut, error) {
		probs := problemsToDTO(in.Body.toRU().Check())
		out := &validateAnexoOut{}
		out.Body.Problems = probs
		out.Body.Valid = len(probs) == 0
		return out, nil
	})

	type buildOut struct {
		Body struct {
			XML string `json:"xml" doc:"Validated Relatório Único Anexo C XML file ready for submission."`
		}
	}
	add(s, huma.Operation{
		OperationID: "build-anexoc",
		Method:      http.MethodPost,
		Path:        "/v1/anexoc/build",
		Tags:        anexoTags,
		Summary:     "Validate and build a Relatório Único Anexo C XML file",
		Description: "Runs ru.Write: checks every rule first and returns the official Anexo C XML file, or 422 listing every problem.",
	}, func(ctx context.Context, in *validateAnexoIn) (*buildOut, error) {
		var buf bytes.Buffer
		if err := ru.Write(&buf, in.Body.toRU()); err != nil {
			return nil, err
		}
		out := &buildOut{}
		out.Body.XML = buf.String()
		return out, nil
	})

	type parseOut struct {
		Body AnexoCDTO
	}
	add(s, huma.Operation{
		OperationID: "parse-anexoc",
		Method:      http.MethodPost,
		Path:        "/v1/anexoc/parse",
		Tags:        anexoTags,
		Summary:     "Parse a Relatório Único Anexo C XML file to JSON",
		Description: "Reads an Anexo C XML file back into structured JSON.",
	}, func(ctx context.Context, in *xmlIn) (*parseOut, error) {
		a, err := ru.Read(strings.NewReader(in.Body.XML))
		if err != nil {
			return nil, err
		}
		return &parseOut{Body: fromRU(a)}, nil
	})

	type summarizeOut struct {
		Body AnexoCSummary
	}
	add(s, huma.Operation{
		OperationID: "summarize-anexoc",
		Method:      http.MethodPost,
		Path:        "/v1/anexoc/summarize",
		Tags:        anexoTags,
		Summary:     "Summarize a Relatório Único Anexo C XML file",
		Description: "Parses an Anexo C XML file and summarizes validity, headcount by situation, training action hours, distinct workers, attendance records, and participant-hours by CNAEF area.",
	}, func(ctx context.Context, in *xmlIn) (*summarizeOut, error) {
		a, err := ru.Read(strings.NewReader(in.Body.XML))
		if err != nil {
			return nil, err
		}
		return &summarizeOut{Body: summarizeAnexoC(a)}, nil
	})
}
