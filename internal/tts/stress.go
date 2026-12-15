package tts

import (
	"bufio"
	"fmt"
	"io"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/rivo/uniseg"
	"golang.org/x/text/unicode/norm"
)

type StressOrigin string

const (
	stressExplicit StressOrigin = "explicit"
	stressYo       StressOrigin = "yo"
	stressContext  StressOrigin = "context"
	stressLexicon  StressOrigin = "lexicon"
)

type Stress struct {
	Offset int          `json:"offset"`
	Origin StressOrigin `json:"origin"`
}

// Lexicon maps a Russian word form to the possible zero-based vowel indices.
// Use ReadLexicon to create one.
type Lexicon map[string][]int

const (
	russianLetters = "абвгдеёжзийклмнопрстуфхцчшщъыьэюя"
	russianVowels  = "аеёиоуыэюя"
	acute          = '\u0301'
)

var words = regexp.MustCompile(`\pL[\pL\pM]*`)

// ReadLexicon reads one Russian word form with a combining acute accent per
// line. Distinct accents for a form are retained as alternatives.
func ReadLexicon(input io.Reader) (Lexicon, error) {
	lexicon := make(Lexicon)
	scanner := bufio.NewScanner(input)
	for line := 1; scanner.Scan(); line++ {
		form := strings.TrimSpace(scanner.Text())
		if line == 1 {
			form = strings.TrimSpace(strings.TrimPrefix(form, "\ufeff"))
		}
		if form == "" || strings.HasPrefix(form, "#") {
			continue
		}
		key, vowels, marked, _, ok := russianWord(form)
		if !ok || len(marked) != 1 || strings.Count(form, string(acute)) != 1 {
			return nil, fmt.Errorf("stress lexicon line %d must contain one Russian word with one acute accent on a vowel", line)
		}
		index := 0
		for vowels[index] != marked[0] {
			index++
		}
		if !containsIndex(lexicon[key], index) {
			lexicon[key] = append(lexicon[key], index)
		}
	}
	return lexicon, scanner.Err()
}

func markStress(text string, russian bool, options Options) []Stress {
	var stress []Stress
	for _, pair := range words.FindAllStringIndex(text, -1) {
		word := Span{pair[0], pair[1]}
		key, vowels, explicit, yo, ok := russianWord(text[word.Start:word.End])
		if !ok || len(vowels) == 0 {
			continue
		}
		if len(explicit) != 0 {
			for _, offset := range explicit {
				stress = append(stress, Stress{word.Start + offset, stressExplicit})
			}
			continue
		}
		if len(yo) == 1 {
			stress = append(stress, Stress{word.Start + yo[0], stressYo})
			continue
		}
		if !russian {
			continue
		}
		if options.ResolveStress != nil {
			offset, found := options.ResolveStress(text, word)
			if found && offset >= word.Start && offset < word.End && containsIndex(vowels, offset-word.Start) {
				stress = append(stress, Stress{offset, stressContext})
				continue
			}
		}
		indices, found := options.Lexicon[key]
		if !found {
			indices = defaultLexicon[key]
		}
		if len(indices) == 1 && indices[0] >= 0 && indices[0] < len(vowels) {
			stress = append(stress, Stress{word.Start + vowels[indices[0]], stressLexicon})
		}
	}
	return stress
}

func containsIndex(indices []int, target int) bool {
	for _, index := range indices {
		if index == target {
			return true
		}
	}
	return false
}

// Normalize individual graphemes for lookup while keeping the offsets in the
// original spelling, including decomposed ё and й.
func russianWord(text string) (key string, vowels, explicit, yo []int, ok bool) {
	var plain strings.Builder
	rest, state := text, -1
	for rest != "" {
		offset := len(text) - len(rest)
		var cluster string
		cluster, rest, _, state = uniseg.FirstGraphemeClusterInString(rest, state)
		normalized := norm.NFC.String(cluster)
		letter, size := utf8.DecodeRuneInString(normalized)
		letter = unicode.ToLower(letter)
		if !strings.ContainsRune(russianLetters, letter) {
			return "", nil, nil, nil, false
		}
		plain.WriteRune(letter)
		vowel := strings.ContainsRune(russianVowels, letter)
		for _, mark := range normalized[size:] {
			if mark != acute || !vowel {
				return "", nil, nil, nil, false
			}
		}
		if vowel {
			vowels = append(vowels, offset)
			if strings.ContainsRune(normalized[size:], acute) {
				explicit = append(explicit, offset)
			}
			if letter == 'ё' {
				yo = append(yo, offset)
			}
		}
	}
	return plain.String(), vowels, explicit, yo, true
}

var defaultLexicon = func() Lexicon {
	lexicon, err := ReadLexicon(strings.NewReader(`а́збука
ба́бушка
благодари́ть
большо́й
бы́стро
ва́жный
ве́тер
ве́чер
внима́ние
вопро́с
вре́мя
всегда́
вчера́
глава́
говори́ть
далеко́
де́душка
де́лать
до́лго
доро́гу
дру́жба
ду́мать
завтра́шний
за́втра
звони́т
звони́ть
звоня́т
здра́вствуйте
игра́ть
интере́сно
исто́рия
кварта́л
киломе́тр
краси́вее
красо́та
ле́стница
маши́на
ме́сяц
музыка́льный
му́зыка
написа́ть
нача́ть
неде́ля
объя́тие
объясни́ть
одна́жды
о́сень
отве́т
откры́ть
письмо́
пого́да
пожалу́йста
позвони́т
поняла́
пото́м
почему́
приве́т
приме́р
прочита́ть
путеше́ствие
расска́з
ребя́та
рисова́ть
сего́дня
се́рдце
ска́зка
сло́жный
смотре́ть
со́лнце
спаси́бо
спроси́ть
страни́ца
теле́га
телефо́н
ти́хо
то́лько
у́лица
у́тро
учи́ться
хорошо́
цвето́к
чита́ть
шокола́д
я́блоко`))
	if err != nil {
		panic(err)
	}
	return lexicon
}()
