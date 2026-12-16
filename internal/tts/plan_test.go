package tts

import (
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"ader/internal/book"
)

func TestPlanSentences(t *testing.T) {
	tests := []struct {
		language string
		text     string
		want     []string
	}{
		{"ru", "«Куда?» — спросил А. С. Пушкин. Цена 3.14 руб. Потом он ушёл…", []string{"«Куда?» — спросил А. С. Пушкин.", "Цена 3.14 руб.", "Потом он ушёл…"}},
		{"ru-RU", "В г. Москве было тихо... Потом стемнело. Туман рассеялся… Видны огни.", []string{"В г. Москве было тихо...", "Потом стемнело.", "Туман рассеялся…", "Видны огни."}},
		{"ru", "— Ты здесь?! — спросил он. Это т. е. пример и т. д. Потом тишина.", []string{"— Ты здесь?! — спросил он.", "Это т. е. пример и т. д.", "Потом тишина."}},
		{"ru", "«Конечно!» — Она улыбнулась. В 2024 г. Потом ушла.", []string{"«Конечно!»", "— Она улыбнулась.", "В 2024 г.", "Потом ушла."}},
		{"en", "Dr. Smith opened example.com. He left at 10:30. “Ready?” She nodded.", []string{"Dr. Smith opened example.com.", "He left at 10:30.", "“Ready?”", "She nodded."}},
		{"en", "He left.\u00a0She stayed. They waited… and listened.", []string{"He left.", "She stayed.", "They waited… and listened."}},
		{"ja", "「本当？」はい。次です。", []string{"「本当？」", "はい。", "次です。"}},
	}
	for _, test := range tests {
		t.Run(test.text, func(t *testing.T) {
			plan := Build(textBook(test.language, "  "+test.text+"  "), Options{})
			var got []string
			for _, sentence := range plan.Sentences {
				got = append(got, sentence.Text)
				source := "  " + test.text + "  "
				if source[sentence.Source.Start:sentence.Source.End] != sentence.Text {
					t.Fatalf("invalid source span: %+v", sentence.Source)
				}
			}
			if !reflect.DeepEqual(got, test.want) {
				t.Fatalf("got %q; want %q", got, test.want)
			}
		})
	}
}

func TestPlanBookOrder(t *testing.T) {
	b := &book.Book{Language: "ru", Contents: []book.Block{
		{Kind: book.ChapterTitle, Children: []book.Block{{Kind: book.Heading, Inlines: []book.Inline{{Text: "Глава"}}}}},
		{Kind: book.Separator},
		{Kind: book.Paragraph, Inlines: []book.Inline{{Text: "За"}, {Text: "полночь", Emphasis: true}, {Kind: book.LineBreak}, {Text: "притихли."}, {Kind: book.Image, Text: "Карта"}, {Text: "мира."}}},
		{Kind: book.Verse, Inlines: []book.Inline{{Text: "Строка"}, {Kind: book.LineBreak}, {Text: "Ещё строка"}}},
	}}
	plan := Build(b, Options{})
	var got []string
	for _, sentence := range plan.Sentences {
		got = append(got, sentence.Text)
	}
	want := []string{"Глава", "Заполночь\nпритихли.", "Карта мира.", "Строка", "Ещё строка"}
	if !reflect.DeepEqual(got, want) || plan.Version != 1 || plan.Language != "ru" {
		t.Fatalf("unexpected plan: %+v", plan)
	}
	heading := plan.Sentences[0]
	if !reflect.DeepEqual(heading.Source.Block, []int{0, 0}) || heading.Phrases[0].RatePercent >= 100 || heading.Phrases[0].PauseAfterMS <= plan.Sentences[2].Phrases[0].PauseAfterMS {
		t.Fatalf("unexpected heading: %+v", heading)
	}
}

func TestPlanProsody(t *testing.T) {
	first := "Когда наступило утро, " + strings.Repeat("очень ", 28) + "рано;"
	second := " почему всё ещё было тихо?"
	plan := Build(textBook("ru", first+second+" Вперёд! Он замолчал…"), Options{})
	phrases := plan.Sentences[0].Phrases
	if len(phrases) != 2 || phrases[0].End != len(first) || phrases[0].Intonation != "continuation" || phrases[1].Intonation != "question" {
		t.Fatalf("unexpected phrasing: %+v", phrases)
	}
	if len(phrases[0].Pauses) != 1 || phrases[0].Pauses[0].Offset != len("Когда наступило утро,") || phrases[0].Pauses[0].MS >= phrases[0].PauseAfterMS {
		t.Fatalf("unexpected internal pauses: %+v", phrases[0])
	}
	for i, want := range []string{"exclamation", "trailing"} {
		if got := plan.Sentences[i+1].Phrases[0].Intonation; got != want {
			t.Fatalf("got intonation %q, want %q", got, want)
		}
	}
	long := strings.Repeat("слово ", 110) + strings.Repeat("a", 320) + " конец."
	sentence := Build(textBook("ru", long), Options{}).Sentences[0]
	end := 0
	for _, phrase := range sentence.Phrases {
		text := sentence.Text[phrase.Start:phrase.End]
		if !utf8.ValidString(text) || strings.TrimSpace(sentence.Text[end:phrase.Start]) != "" || (utf8.RuneCountInString(text) > phraseLimit && strings.Contains(text, " ")) {
			t.Fatalf("invalid phrase: %+v %q", phrase, text)
		}
		end = phrase.End
	}
	if end != len(sentence.Text) {
		t.Fatalf("phrases stop at %d of %d", end, len(sentence.Text))
	}
}

func TestPlanDialogueProsody(t *testing.T) {
	plan := Build(textBook("ru", "«Ты придёшь?» — спросил он."), Options{})
	phrase := plan.Sentences[0].Phrases[0]
	if phrase.Intonation != "falling" || len(phrase.Pauses) != 1 || phrase.Pauses[0].Intonation != "question" {
		t.Fatalf("unexpected dialogue phrasing: %+v", phrase)
	}
}

func TestPlanStress(t *testing.T) {
	lexicon, err := ReadLexicon(strings.NewReader("# extra word forms\nму́ка\nмука́\nбу́лочки\n"))
	if err != nil {
		t.Fatal(err)
	}
	var hasContext bool
	options := Options{Lexicon: lexicon, ResolveStress: func(sentence string, word Span) (int, bool) {
		switch sentence[word.Start:word.End] {
		case "замок":
			hasContext = strings.Contains(sentence, "двери")
			return word.Start + len("зам"), true
		case "груша":
			return word.Start + 1, true // Inside a UTF-8 rune.
		}
		return 0, false
	}}
	plan := Build(textBook("ru-RU", "Ёлка, ЗВОНИТ, за́мок, мука, бу́лочки, БУЛОЧКИ, замок двери, груша."), options)
	sentence := plan.Sentences[0]
	var got []string
	for _, mark := range sentence.Stress {
		vowel, _ := utf8.DecodeRuneInString(sentence.Text[mark.Offset:])
		got = append(got, string(vowel)+"/"+string(mark.Origin))
	}
	want := []string{"Ё/yo", "И/lexicon", "а/explicit", "у/explicit", "У/lexicon", "о/context"}
	if !reflect.DeepEqual(got, want) || !hasContext {
		t.Fatalf("got stress %q, full context %t; want %q", got, hasContext, want)
	}
	if got := Build(textBook("uk", "звонит, яблуко."), options).Sentences[0].Stress; len(got) != 0 {
		t.Fatalf("applied Russian lexicon to Ukrainian: %+v", got)
	}
	if got := Build(textBook("", "123. 🎶"), Options{}); got.Language != "" {
		t.Fatalf("unexpected language: %q", got.Language)
	}
}

func TestSpeechLanguage(t *testing.T) {
	for _, tc := range []struct{ tag, text, want string }{
		{"ru-RU", "English title", "ru-RU"},
		{"fr-FR", "Bonjour", "fr-FR"},
		{"", "Звонит телефон. Да.", "ru"},
		{"und", "The opening sentence is English.", "en"},
		{"", "日本語の文章です。", ""},
		{"", "Espresso. Звонит телефон.", "ru"},
		{"", "Українська книжка.", "uk"},
	} {
		if got := BookLanguage(textBook(tc.tag, tc.text)); got != tc.want {
			t.Errorf("language for %q/%q = %q, want %q", tc.tag, tc.text, got, tc.want)
		}
	}
	plan := Build(textBook("", "Звонит телефон."), Options{})
	if plan.Language != "ru" || len(plan.Sentences[0].Stress) != 2 {
		t.Fatalf("Russian stress dictionary not selected: %+v", plan)
	}
}

func TestReadLexiconRejectsMalformedForms(t *testing.T) {
	for _, word := range []string{"неотмеченный", "б́уква", "сло́ва́", "два сло́ва"} {
		if _, err := ReadLexicon(strings.NewReader(word)); err == nil {
			t.Errorf("accepted %q", word)
		}
	}
}

func textBook(language, text string) *book.Book {
	return &book.Book{Language: language, Contents: []book.Block{{Inlines: []book.Inline{{Text: text}}}}}
}
