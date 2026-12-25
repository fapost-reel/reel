package verify

import (
	"regexp"
	"slices"
	"strings"
)

var (
	// rebuilds are how a test of Laravel empties the database it is pointed at.
	rebuilds = regexp.MustCompile(`RefreshDatabase|DatabaseMigrations|DatabaseTruncation|migrate:fresh`)
	// phpunitNames is a variable of phpunit.xml, envNames one of .env.testing, that gives the tests
	// a database of their own.
	phpunitNames = regexp.MustCompile(`name\s*=\s*["'](DB_DATABASE|DB_URL|DATABASE_URL)["']`)
	phpunitKind  = regexp.MustCompile(`<(env|server)\b[^>]*>`)
	envNames     = regexp.MustCompile(`(?m)^[ \t]*(export[ \t]+)?((DB_DATABASE|DB_URL|DATABASE_URL)[ \t]*=[ \t]*["']?[^ \t\r\n"'#]|DB_CONNECTION[ \t]*=[ \t]*["']?sqlite\b)`)
	xmlComment   = regexp.MustCompile(`(?s)<!--.*?(-->|$)`)
	sqliteName   = regexp.MustCompile(`name\s*=\s*["']DB_CONNECTION["']`)
	sqliteValue  = regexp.MustCompile(`value\s*=\s*["']sqlite["']`)
)

// TestsFolder is the folder whose files DatabaseRefusal reads beside .env, phpunit.xml,
// phpunit.xml.dist and .env.testing.
const TestsFolder = "tests/"

// DatabaseRefusal says why the tests of a project on PHP may not run where its database is within
// reach, "" when they may: the tree has a .env, its tests rebuild a database, and nothing names
// another one for them. It guards against an ordinary mistake, not against code that means harm.
// tree holds the files on the disk, ignored ones among them.
func DatabaseRefusal(profiles []string, tree Tree) (string, error) {
	files := tree.Files()
	if _, ok := files[".env"]; !ok || !slices.Contains(profiles, "php") && !slices.Contains(profiles, "laravel") {
		return "", nil
	}
	read := func(name string) (string, error) {
		if link, ok := files[name]; !ok || link {
			return "", nil
		}
		content, err := tree.Read(name)
		return string(content), err
	}
	// PHPUnit reads the .dist file only where there is no other.
	config := "phpunit.xml"
	if _, ok := files[config]; !ok {
		config += ".dist"
	}
	xml, err := read(config)
	if err != nil {
		return "", err
	}
	xml = xmlComment.ReplaceAllString(xml, "")
	testing, err := read(".env.testing")
	if err != nil {
		return "", err
	}
	sqlite := slices.ContainsFunc(phpunitKind.FindAllString(xml, -1), func(tag string) bool {
		return sqliteName.MatchString(tag) && sqliteValue.MatchString(tag)
	})
	if phpunitNames.MatchString(xml) || sqlite || envNames.MatchString(testing) {
		return "", nil
	}
	for name := range files {
		if !strings.HasPrefix(name, TestsFolder) || !strings.HasSuffix(name, ".php") {
			continue
		}
		text, err := read(name)
		if err != nil {
			return "", err
		}
		if rebuilds.MatchString(text) {
			return "the tests could empty the database that .env names: they rebuild it, and neither " + config +
				" nor .env.testing names a database of their own; name one there (DB_DATABASE, or DB_CONNECTION=sqlite)", nil
		}
	}
	return "", nil
}
