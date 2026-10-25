package evidence

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"

	"github.com/aiopensourcedata/cluster-brain/internal/diagnosis"
	"github.com/aiopensourcedata/cluster-brain/internal/tools"
)

// Capture consumes the platform's bounded SSE contract. An error event is a
// terminal failed run, while EOF without done/error is an incomplete transport.
// No bundle is accepted without metadata from a server supporting this schema.
func Capture(reader io.Reader) (Bundle, error) {
	b := Bundle{SchemaVersion: SchemaVersion, Evidence: []tools.Evidence{}, Warnings: []string{}}
	scanner := bufio.NewScanner(io.LimitReader(reader, MaxBundleBytes+1))
	scanner.Buffer(make([]byte, 4096), 256<<10)
	var event string
	var data strings.Builder
	bytesRead := 0
	haveRun := false
	for scanner.Scan() {
		line := strings.TrimSuffix(scanner.Text(), "\r")
		bytesRead += len(scanner.Bytes()) + 1
		if bytesRead > MaxBundleBytes {
			return b, errors.New("investigation stream exceeds 2 MiB limit")
		}
		if strings.HasPrefix(line, "event:") {
			event = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		} else if strings.HasPrefix(line, "data:") {
			if data.Len() > 0 {
				data.WriteByte('\n')
			}
			data.WriteString(strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
		} else if line == "" {
			raw := []byte(data.String())
			var err error
			switch event {
			case "run":
				if haveRun {
					return b, errors.New("duplicate run metadata")
				}
				err = json.Unmarshal(raw, &b.Run)
				haveRun = true
			case "scope":
				if !json.Valid(raw) {
					return b, errors.New("invalid scope event")
				}
				b.Scope = append(json.RawMessage(nil), raw...)
			case "evidence":
				var item tools.Evidence
				err = json.Unmarshal(raw, &item)
				b.Evidence = append(b.Evidence, item)
				if len(b.Evidence) > 24 {
					return b, errors.New("too many evidence entries")
				}
			case "retrieval":
				if b.Retrieval != nil {
					return b, errors.New("duplicate retrieval report")
				}
				b.Retrieval = &Retrieval{}
				err = json.Unmarshal(raw, b.Retrieval)
				if len(b.Retrieval.Records) > MaxRetrievalRecords {
					return b, errors.New("too many retrieval records")
				}
			case "diagnosis":
				if b.Diagnosis != nil {
					return b, errors.New("duplicate diagnosis event")
				}
				var answer diagnosis.Answer
				answer, err = diagnosis.Decode(raw, b.Evidence)
				if err == nil {
					b.Diagnosis = &answer
				}
			case "token":
				var token struct {
					Text string `json:"text"`
				}
				err = json.Unmarshal(raw, &token)
				b.Answer += token.Text
				if len(b.Answer) > 16<<10 {
					return b, errors.New("answer exceeds output limit")
				}
			case "done", "error":
				if !haveRun {
					return b, errors.New("server did not supply run metadata")
				}
				if event == "done" {
					var result struct {
						Warnings   []string  `json:"warnings"`
						FinishedAt time.Time `json:"finishedAt"`
					}
					err = json.Unmarshal(raw, &result)
					b.Warnings = append(b.Warnings, result.Warnings...)
					b.Outcome = "complete"
					b.FinishedAt = result.FinishedAt
				} else {
					var result struct {
						Message    string    `json:"message"`
						FinishedAt time.Time `json:"finishedAt"`
					}
					err = json.Unmarshal(raw, &result)
					b.Failure = result.Message
					b.Outcome = "failed"
					b.FinishedAt = result.FinishedAt
				}
				if err != nil {
					return b, errors.New("invalid terminal stream event")
				}
				return b, b.Validate()
			}
			if err != nil {
				return b, errors.New("invalid investigation stream event")
			}
			event = ""
			data.Reset()
		}
	}
	if err := scanner.Err(); err != nil {
		return b, errors.New("could not read bounded investigation stream")
	}
	return b, errors.New("incomplete investigation stream: missing terminal event")
}
