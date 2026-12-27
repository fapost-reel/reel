package lead

import (
	"context"
	"slices"

	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/settings"
)

// languages are the names of those the person chose, "" where they chose none.
func (l *Leader) languages(ctx context.Context) (spoken, documents string, err error) {
	err = l.Engine.Store.Read(ctx, func(tx nodes.Tx) error {
		m, err := tx.Machine()
		spoken, documents = settings.LanguageName(m.Spoken), settings.LanguageName(m.Documents)
		return err
	})
	return spoken, documents, err
}

// inLanguage is the instruction of a conversation with the languages the person chose.
func (l *Leader) inLanguage(ctx context.Context, instruction []byte) ([]byte, error) {
	spoken, documents, err := l.languages(ctx)
	if err != nil {
		return nil, err
	}
	text := ""
	if spoken != "" {
		text += "Speak " + spoken + " from your first message on. When the person writes in another language, go on in theirs.\n"
	}
	if documents != "" {
		text += "Documents of the project you write in " + documents + ", unless the person asks for another language or the project's knowledge names one.\n"
	}
	return append(slices.Clone(instruction), chosenLanguages(text)...), nil
}

// stageLanguage is what a stage is told of the languages the person chose, nil for nothing.
func (l *Leader) stageLanguage(ctx context.Context) ([]byte, error) {
	spoken, documents, err := l.languages(ctx)
	if err != nil {
		return nil, err
	}
	text := ""
	if spoken != "" {
		text += "What leads to the change, and the questions, you write in " + spoken + " and not in the language of the brief.\n"
	}
	if documents != "" {
		text += "The reports that are sent out, code comments and knowledge documents you write in " + documents + " when the project's knowledge names no language.\n"
	}
	return chosenLanguages(text), nil
}

func chosenLanguages(text string) []byte {
	if text == "" {
		return nil
	}
	return []byte("\n## Languages\n\nThe person chose these in Reel's settings. They stand over what is said of languages above; headings and keys that Reel names stay as they are given.\n\n" + text)
}
