package settings

// Language is one an agent may be told to speak or to write documents in.
type Language struct {
	// Code is what is kept, Name what an agent is told, Own what its speakers call it.
	Code, Name, Own string
}

// Languages are those a person may choose from.
func Languages() []Language {
	return []Language{
		{"en", "English", "English"},
		{"uk", "Ukrainian", "Українська"},
		{"ru", "Russian", "Русский"},
		{"cs", "Czech", "Čeština"},
		{"de", "German", "Deutsch"},
		{"es", "Spanish", "Español"},
		{"fr", "French", "Français"},
		{"it", "Italian", "Italiano"},
		{"nl", "Dutch", "Nederlands"},
		{"pl", "Polish", "Polski"},
		{"pt", "Portuguese", "Português"},
		{"ro", "Romanian", "Română"},
		{"tr", "Turkish", "Türkçe"},
		{"ja", "Japanese", "日本語"},
		{"ko", "Korean", "한국어"},
		{"zh", "Chinese", "中文"},
	}
}

// LanguageName is what an agent is told of a kept code, "" for none and for one that is not known.
func LanguageName(code string) string {
	for _, l := range Languages() {
		if l.Code == code {
			return l.Name
		}
	}
	return ""
}
