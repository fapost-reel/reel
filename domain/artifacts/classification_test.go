package artifacts

import "testing"

// An answer that names no class or no reason is a failed attempt: taken for anything, it would be
// taken for the lowest class.
func TestAClassificationNamesItsClassAndReason(t *testing.T) {
	t.Parallel()
	good := "---\nclass: T1\nclass_reason: a revert takes it back\n---\n# Class\n"
	if err := Check(Classification, []byte(good)); err != nil {
		t.Fatal(err)
	}
	if class, reason := AskedClass(Classification, []byte(good)); class != "T1" || reason != "a revert takes it back" {
		t.Errorf("%q %q", class, reason)
	}
	for name, broken := range map[string]string{
		"empty":           " \n",
		"not text":        "---\nclass: T1\nclass_reason: r\n---\n\xff",
		"no front matter": "# Class\n\nT1\n",
		"no class":        "---\nclass_reason: small\n---\n",
		"an empty class":  "---\nclass:\nclass_reason: small\n---\n",
		"no reason":       "---\nclass: T1\n---\n",
		"a blank reason":  "---\nclass: T1\nclass_reason: \"  \"\n---\n",
		"a class of none": "---\nclass: T5\nclass_reason: small\n---\n",
		"a word":          "---\nclass: trivial\nclass_reason: small\n---\n",
	} {
		if err := Check(Classification, []byte(broken)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if !Classification.Known() {
		t.Error("the kind is not known")
	}
}
