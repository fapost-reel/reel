package artifacts

import "testing"

func TestCheckRefusesAQuestionNobodyCouldDecide(t *testing.T) {
	const good = `{"questions":[{"id":"q1","text":"Which store?","options":["sqlite","postgres"],"recommended":"sqlite","reason":"one machine"}]}`
	if err := Check(Questions, []byte(good)); err != nil {
		t.Fatalf("a full question: %v", err)
	}
	for name, content := range map[string]string{
		"not JSON":                         `Which store?`,
		"no questions":                     `{"questions":[]}`,
		"no recommendation":                `{"questions":[{"id":"q1","text":"t","options":["a","b"],"reason":"r"}]}`,
		"recommendation not an option":     `{"questions":[{"id":"q1","text":"t","options":["a","b"],"recommended":"c","reason":"r"}]}`,
		"no reason for it":                 `{"questions":[{"id":"q1","text":"t","options":["a","b"],"recommended":"a","reason":" "}]}`,
		"no options":                       `{"questions":[{"id":"q1","text":"t","recommended":"a","reason":"r"}]}`,
		"an empty option":                  `{"questions":[{"id":"q1","text":"t","options":["a",""],"recommended":"a","reason":"r"}]}`,
		"no text":                          `{"questions":[{"id":"q1","options":["a","b"],"recommended":"a","reason":"r"}]}`,
		"no id":                            `{"questions":[{"text":"t","options":["a","b"],"recommended":"a","reason":"r"}]}`,
		"one id twice":                     `{"questions":[{"id":"q","text":"t","options":["a"],"recommended":"a","reason":"r"},{"id":"q","text":"u","options":["a"],"recommended":"a","reason":"r"}]}`,
		"a second question without advice": `{"questions":[{"id":"q1","text":"t","options":["a"],"recommended":"a","reason":"r"},{"id":"q2","text":"u","options":["a"]}]}`,
	} {
		if err := Check(Questions, []byte(content)); err == nil {
			t.Errorf("%s: Check accepted %s", name, content)
		}
	}
}

func TestCheckOtherKinds(t *testing.T) {
	for name, c := range map[string]struct {
		kind    Kind
		content string
		ok      bool
	}{
		"text":                  {Specification, "# Spec\n", true},
		"a raised class":        {Specification, "---\nclass: T3\n---\n# Spec\n", true},
		"a class Jig has not":   {Specification, "---\nclass: T9\n---\n# Spec\n", false},
		"blank":                 {Change, " \n\t", false},
		"not text":              {Change, "\xff\xfe", false},
		"answers":               {Answers, `{"answers":[{"id":"q1","choice":"a"}]}`, true},
		"answers with a gap":    {Answers, `{"answers":[{"id":"q1"}]}`, false},
		"a kind nobody defined": {"poem", "x", false},
	} {
		if err := Check(c.kind, []byte(c.content)); (err == nil) != c.ok {
			t.Errorf("%s: Check = %v, want ok %v", name, err, c.ok)
		}
	}
}
