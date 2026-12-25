package verify

import (
	"regexp"
	"slices"
	"strings"
)

var (
	// rebuilds are how a test of Laravel empties the database it is pointed at.
	rebuilds     = regexp.MustCompile(`RefreshDatabase|DatabaseMigrations|DatabaseTruncation|migrate:fresh`)
	phpunitKind  = regexp.MustCompile(`<(?:env|server)\b[^>]*>`)
	xmlAttribute = regexp.MustCompile(`\b(name|value)\s*=\s*(?:"([^"]*)"|'([^']*)')`)
	xmlComment   = regexp.MustCompile(`(?s)<!--.*?(-->|$)`)
	envLine      = regexp.MustCompile(`(?m)^[ \t]*(?:export[ \t]+)?(DB_\w+|DATABASE_URL)[ \t]*=[ \t]*(?:"([^"\n]*)"|'([^'\n]*)'|([^ \t\r\n#]*))`)
)

// TestsFolder is the folder whose files DatabaseRefusal reads beside .env, phpunit.xml,
// phpunit.xml.dist and .env.testing.
const TestsFolder = "tests/"

// DatabaseRefusal says why the tests of a project on PHP may not run where its database is within
// reach, "" when they may: the tree has a .env, its tests rebuild a database, and nothing names
// another one for them than .env does. It guards against an ordinary mistake, not against code that means harm.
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
	env, err := read(".env")
	if err != nil {
		return "", err
	}
	if ownDatabase(envValues(env), envValues(testing), phpunitValues(xml)) {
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
				" nor .env.testing names a database of another name; name one there (DB_DATABASE, or DB_CONNECTION=sqlite)", nil
		}
	}
	return "", nil
}

// envValues are the variables of a database a .env file sets, the last of a name counting.
func envValues(text string) map[string]string {
	values := map[string]string{}
	for _, m := range envLine.FindAllStringSubmatch(text, -1) {
		values[m[1]] = m[2] + m[3] + m[4]
	}
	return values
}

// phpunitValues are the variables that phpunit.xml sets.
func phpunitValues(text string) map[string]string {
	values := map[string]string{}
	for _, tag := range phpunitKind.FindAllString(text, -1) {
		var name, value string
		for _, m := range xmlAttribute.FindAllStringSubmatch(tag, -1) {
			if m[1] == "name" {
				name = m[2] + m[3]
			} else {
				value = m[2] + m[3]
			}
		}
		values[name] = value
	}
	return values
}

// ownDatabase says whether the tests, which read .env.testing in place of .env where there is one,
// and phpunit.xml over both, name another database than .env. What cannot be told apart is the same
// one: an empty value, one made of a variable, another case of the letters.
func ownDatabase(env, testing, phpunit map[string]string) bool {
	if len(testing) == 0 {
		testing = env
	}
	asked := func(name string) string {
		if value, ok := phpunit[name]; ok {
			return value
		}
		return testing[name]
	}
	other := func(name string) bool {
		value := asked(name)
		return value != "" && !strings.Contains(value, "$") && !strings.EqualFold(value, env[name])
	}
	// An address holds the name of the database and goes before all else.
	for _, name := range []string{"DB_URL", "DATABASE_URL"} {
		if asked(name) != "" {
			return other(name)
		}
	}
	return other("DB_DATABASE") || strings.EqualFold(asked("DB_CONNECTION"), "sqlite") && !strings.EqualFold(env["DB_CONNECTION"], "sqlite")
}
