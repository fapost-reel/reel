package verify

import (
	"maps"
	"net/url"
	"path"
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

// TestsFolder is the folder whose files DatabaseRefusal reads beside DatabaseFiles.
const TestsFolder = "tests/"

// cachedConfig is Laravel's cached config: with it neither .env nor phpunit.xml is read.
const cachedConfig = "bootstrap/cache/config.php"

// DatabaseFiles are the files that say which database the tests of a project use.
var DatabaseFiles = []string{".env", ".env.testing", "phpunit.xml", "phpunit.xml.dist", cachedConfig}

// DatabaseRefusal says why the tests of a project on PHP may not run where its database is within
// reach, "" when they may: the tree has a .env, its tests rebuild a database, and that one is not
// known to have another name than any .env may mean. It guards against an ordinary mistake, not
// against code that means harm. tree holds the files on the disk, ignored ones among them.
func DatabaseRefusal(profiles []string, tree Tree) (string, error) {
	files := tree.Files()
	if _, ok := files[".env"]; !ok || !slices.Contains(profiles, "php") && !slices.Contains(profiles, "laravel") {
		return "", nil
	}
	var rebuild bool
	for name, link := range files {
		if !strings.HasPrefix(name+"/", TestsFolder) || !link && !strings.HasSuffix(name, ".php") {
			continue
		}
		// What a link leads to is not read, and may be such a test.
		if link {
			rebuild = true
			break
		}
		text, err := tree.Read(name)
		if err != nil {
			return "", err
		}
		if rebuild = rebuilds.Match(text); rebuild {
			break
		}
	}
	if !rebuild {
		return "", nil
	}
	const could = "the tests could empty the database that .env names: they rebuild it, and "
	if _, ok := files[cachedConfig]; ok {
		return could + "with " + cachedConfig + " there they read no other settings; remove it with php artisan config:clear", nil
	}
	// PHPUnit reads the .dist file only where there is no other.
	config := "phpunit.xml"
	if _, ok := files[config]; !ok {
		config += ".dist"
	}
	refused := could + "neither " + config + " nor .env.testing, which counts where " + config +
		" sets APP_ENV to testing, surely names another one; name one there (DB_DATABASE, or DB_CONNECTION=sqlite with DB_DATABASE=:memory:)"
	text := map[string]string{}
	for _, name := range []string{".env", ".env.testing", config} {
		link, ok := files[name]
		if !ok {
			continue
		}
		if link {
			return refused + "; " + name + " is a link, which is not read", nil
		}
		content, err := tree.Read(name)
		if err != nil {
			return "", err
		}
		text[name] = string(content)
	}
	phpunit := phpunitValues(xmlComment.ReplaceAllString(text[config], ""))
	env := envValues(text[".env"])
	tests := env
	if _, ok := files[".env.testing"]; ok && phpunit["APP_ENV"] == "testing" {
		tests = envValues(text[".env.testing"])
	}
	tests = maps.Clone(tests)
	maps.Copy(tests, phpunit)
	if ownDatabase(env, tests) {
		return "", nil
	}
	return refused, nil
}

// untold stands for a value that cannot be told.
const untold = "$"

func set(values map[string]string, name, value string) {
	// Which of two counts depends on who reads them.
	if was, ok := values[name]; ok && was != value {
		value = untold
	}
	values[name] = value
}

// envValues are the variables of a database a .env file sets.
func envValues(text string) map[string]string {
	values := map[string]string{}
	for _, m := range envLine.FindAllStringSubmatch(text, -1) {
		set(values, m[1], m[2]+m[3]+m[4])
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
		set(values, name, value)
	}
	return values
}

var addresses = []string{"DB_URL", "DATABASE_URL"}

// databases are the names of a database that values may mean, in small letters, and whether all of
// them can be told. An address goes before DB_DATABASE where it names one; with every, both count.
func databases(values map[string]string, every bool) (names []string, told bool) {
	told = true
	add := func(name string) {
		told = told && !strings.Contains(name, untold)
		names = append(names, strings.ToLower(name))
	}
	named := false
	for _, variable := range addresses {
		value := values[variable]
		if value == "" {
			continue
		}
		at, err := url.Parse(value)
		if err != nil || strings.ContainsAny(value, untold+"#") {
			return nil, false
		}
		if name := strings.Trim(at.Path, "/"); name != "" {
			named = true
			add(name)
		}
	}
	if name := values["DB_DATABASE"]; name != "" && (every || !named) {
		add(name)
	}
	return names, told
}

// ownDatabase says whether the tests are known to use another database than .env names.
func ownDatabase(env, tests map[string]string) bool {
	theirs, told := databases(tests, false)
	if !told {
		return false
	}
	addressed := slices.ContainsFunc(addresses, func(name string) bool { return tests[name] != "" })
	if !addressed && strings.EqualFold(tests["DB_CONNECTION"], "sqlite") {
		// A file of its own, or in memory, whatever a server in .env is called.
		connection := env["DB_CONNECTION"]
		if connection != "" && !strings.Contains(connection, untold) && !strings.EqualFold(connection, "sqlite") {
			return true
		}
	}
	working, told := databases(env, true)
	if !told || len(theirs) == 0 {
		return false
	}
	if len(working) == 0 {
		// What Laravel's own config falls back to.
		working = []string{"laravel", "forge", "database.sqlite"}
	}
	return !slices.ContainsFunc(theirs, func(name string) bool {
		return slices.ContainsFunc(working, func(other string) bool { return path.Base(name) == path.Base(other) })
	})
}
