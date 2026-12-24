package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"ader/internal/mobi/mobitest"
	"ader/internal/tts"
)

func TestMOBICommand(t *testing.T) {
	if os.Getenv("ADER_TEST_MOBI_COMMAND") == "1" {
		os.Args = append([]string{"ader"}, flag.Args()...)
		flag.CommandLine = flag.NewFlagSet("ader", flag.ExitOnError)
		flag.CommandLine.Usage = func() { flag.Usage() }
		main()
		os.Exit(0)
	}
	dir := t.TempDir()
	input := mobitest.Book{Locale: 0x409, Text: [][]byte{[]byte("<p>First sen"), []byte("tence.</p><p>Second sentence.</p>")}}
	path := input.Write(t, dir, "book.mobi")
	run := func(args ...string) (string, error) {
		cmd := exec.Command(os.Args[0], append([]string{"-test.run=^TestMOBICommand$", "--"}, args...)...)
		cmd.Env = append(os.Environ(), "ADER_TEST_MOBI_COMMAND=1", "HOME="+dir, "XDG_STATE_HOME="+dir, "LOCALAPPDATA="+dir)
		output, err := cmd.CombinedOutput()
		return string(output), err
	}
	output, err := run("-speech-plan", path)
	var plan tts.Plan
	if err != nil || json.Unmarshal([]byte(output), &plan) != nil || plan.Language != "en" || len(plan.Sentences) != 2 || plan.Sentences[0].Text != "First sentence." || plan.Sentences[1].Text != "Second sentence." {
		t.Fatalf("plan = %s, %v", output, err)
	}
	if help, err := run("-help"); err != nil || !strings.Contains(help, "book.mobi") {
		t.Fatalf("help = %s, %v", help, err)
	}
	input.Encryption = 2
	for file, reason := range map[string]string{input.Write(t, dir, "encrypted.mobi"): "DRM", "book.azw3": ".mobi"} {
		out, err := run(file)
		exit, ok := err.(*exec.ExitError)
		if !ok || exit.ExitCode() != 1 || !strings.Contains(out, reason) {
			t.Fatalf("open %s = %s, %v", file, out, err)
		}
	}
}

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
