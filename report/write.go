package report

import (
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"path/filepath"
)

// WriteText writes one line per finding:
//
//	file:line:col: kind: name (reason)
//
// File names under base are written relative to it.
func WriteText(w io.Writer, fs []Finding, base string) error {
	for _, f := range fs {
		file, _ := relative(base, f.Pos.Filename)
		if _, err := fmt.Fprintf(w, "%s:%d:%d: %s: %s (%s)\n",
			file, f.Pos.Line, f.Pos.Column, f.Kind, f.Name, f.Reason); err != nil {
			return err
		}
	}
	return nil
}

type jsonFinding struct {
	Kind    Kind   `json:"kind"`
	Name    string `json:"name"`
	Package string `json:"package"`
	File    string `json:"file"`
	Line    int    `json:"line"`
	Column  int    `json:"column"`
	Reason  string `json:"reason"`
}

// WriteJSON writes the findings as a JSON array. File names under base are
// written relative to it.
func WriteJSON(w io.Writer, fs []Finding, base string) error {
	out := make([]jsonFinding, 0, len(fs))
	for _, f := range fs {
		file, _ := relative(base, f.Pos.Filename)
		out = append(out, jsonFinding{f.Kind, f.Name, f.Package, file, f.Pos.Line, f.Pos.Column, f.Reason})
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(out)
}

// SARIF 2.1.0, restricted to the properties deadscan emits.
type (
	sarifLog struct {
		Schema  string     `json:"$schema"`
		Version string     `json:"version"`
		Runs    []sarifRun `json:"runs"`
	}
	sarifRun struct {
		Tool    sarifTool     `json:"tool"`
		Results []sarifResult `json:"results"`
	}
	sarifTool struct {
		Driver sarifDriver `json:"driver"`
	}
	sarifDriver struct {
		Name           string      `json:"name"`
		InformationURI string      `json:"informationUri"`
		Rules          []sarifRule `json:"rules"`
	}
	sarifRule struct {
		ID               string       `json:"id"`
		ShortDescription sarifMessage `json:"shortDescription"`
		DefaultConfig    sarifConfig  `json:"defaultConfiguration"`
	}
	sarifConfig struct {
		Level string `json:"level"`
	}
	sarifMessage struct {
		Text string `json:"text"`
	}
	sarifResult struct {
		RuleID       string            `json:"ruleId"`
		RuleIndex    int               `json:"ruleIndex"`
		Level        string            `json:"level"`
		Message      sarifMessage      `json:"message"`
		Locations    []sarifLocation   `json:"locations"`
		Fingerprints map[string]string `json:"partialFingerprints"`
	}
	sarifLocation struct {
		Physical sarifPhysical `json:"physicalLocation"`
	}
	sarifPhysical struct {
		Artifact sarifArtifact `json:"artifactLocation"`
		Region   sarifRegion   `json:"region"`
	}
	sarifArtifact struct {
		URI string `json:"uri"`
	}
	sarifRegion struct {
		StartLine   int `json:"startLine"`
		StartColumn int `json:"startColumn"`
	}
)

func level(k Kind) string {
	if k == CanUnexport {
		return "note"
	}
	return "warning"
}

// WriteSARIF writes the findings as a SARIF 2.1.0 log. Files under base
// get URIs relative to it; other files get absolute file URIs.
func WriteSARIF(w io.Writer, fs []Finding, base string) error {
	driver := sarifDriver{Name: "deadscan", InformationURI: "https://github.com/nkkumawat/deadscan"}
	index := map[Kind]int{}
	for i, k := range kinds {
		index[k.kind] = i
		driver.Rules = append(driver.Rules, sarifRule{
			ID:               string(k.kind),
			ShortDescription: sarifMessage{k.desc},
			DefaultConfig:    sarifConfig{level(k.kind)},
		})
	}
	results := make([]sarifResult, 0, len(fs))
	for _, f := range fs {
		uri, ok := relative(base, f.Pos.Filename)
		if !ok {
			uri = (&url.URL{Scheme: "file", Path: filepath.ToSlash(f.Pos.Filename)}).String()
		} else {
			uri = (&url.URL{Path: uri}).String()
		}
		results = append(results, sarifResult{
			RuleID:    string(f.Kind),
			RuleIndex: index[f.Kind],
			Level:     level(f.Kind),
			Message:   sarifMessage{fmt.Sprintf("%s: %s", f.Name, f.Reason)},
			Locations: []sarifLocation{{sarifPhysical{
				Artifact: sarifArtifact{URI: uri},
				Region:   sarifRegion{StartLine: f.Pos.Line, StartColumn: f.Pos.Column},
			}}},
			Fingerprints: map[string]string{"deadscan/v1": baselineKey(f)},
		})
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(sarifLog{
		Schema:  "https://json.schemastore.org/sarif-2.1.0.json",
		Version: "2.1.0",
		Runs:    []sarifRun{{Tool: sarifTool{driver}, Results: results}},
	})
}
