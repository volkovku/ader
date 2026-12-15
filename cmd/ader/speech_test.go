package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"ader/internal/tts"
)

func TestExportSpeechPlan(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "speech.fb2")
	const fb2 = `<FictionBook xmlns="http://www.gribuser.ru/xml/fictionbook/2.0">
<description><title-info><book-title>Книга</book-title><lang>ru</lang></title-info></description>
<body><section><p>Замок закрыт.</p></section></body></FictionBook>`
	if err := os.WriteFile(path, []byte(fb2), 0600); err != nil {
		t.Fatal(err)
	}
	lexicon := filepath.Join(dir, "stress.txt")
	if err := os.WriteFile(lexicon, []byte("замо́к\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	if err := exportSpeechPlan(&output, path, lexicon); err != nil {
		t.Fatal(err)
	}
	var plan tts.Plan
	if err := json.Unmarshal(output.Bytes(), &plan); err != nil {
		t.Fatal(err)
	}
	if len(plan.Sentences) != 1 || plan.Language != "ru" {
		t.Fatalf("unexpected plan: %+v", plan)
	}
	sentence := plan.Sentences[0]
	if sentence.Text != "Замок закрыт." || len(sentence.Stress) != 1 || sentence.Stress[0].Offset != len("Зам") {
		t.Fatalf("unexpected sentence: %+v", sentence)
	}
}
