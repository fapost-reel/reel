package verify

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"maps"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
)

var (
	// laravel are the packages, as composer names them, whose tests connect to the database of .env.
	laravel = regexp.MustCompile(`(?i)"(?:laravel\\?/framework|laravel\\?/lumen-framework|illuminate\\?/database|orchestra\\?/testbench)"`)
	envLine = regexp.MustCompile(`(?m)^[ \t]*(?:export[ \t]+)?["']?(DB_\w+|DATABASE_URL|APP_ENV|APP_CONFIG_CACHE|APP_BASE_PATH)["']?[ \t]*=[ \t]*(?:"([^"\n]*)"|'([^'\n]*)'|([^ \t\r\n#]*))`)
	// plainName is a name of a database, or a path of its file, that means what it says everywhere.
	plainName = regexp.MustCompile(`^[A-Za-z0-9_.:/ -]+$`)
)

const (
	// EnvironmentFiles begin the names of the files in the root that Laravel reads in place of .env,
	// each in the environment it is named after.
	EnvironmentFiles = ".env."
	// Packages is the folder of composer's packages. Where it is a link, Laravel takes the folder
	// beside what it leads to for the project.
	Packages = "vendor"
	// memory is a database of SQLite that nothing else can see.
	memory = ":memory:"
)

// cachedConfigs are where Laravel's cached config lies: with one neither .env nor phpunit.xml is read.
// A folder .laravel goes before bootstrap.
var cachedConfigs = []string{"bootstrap/cache/config.php", ".laravel/cache/config.php"}

// phpunitDist are the files PHPUnit reads where there is no phpunit.xml. Before version 10 it knows
// the last one alone.
var phpunitDist = []string{"phpunit.dist.xml", "phpunit.xml.dist"}

// DatabaseFiles are the files that say whether a project uses Laravel and which database its tests use,
// beside those of EnvironmentFiles.
var DatabaseFiles = slices.Concat([]string{".env", "phpunit.xml", "artisan", Packages}, cachedConfigs, phpunitDist, composerFiles)

// DatabaseRefusal says why the tests of a project on PHP may not run where its database is within
// reach, "" when they may: the project uses Laravel, a .env or the container may name its database, and
// that of the tests is not known to have another name than any .env may mean. No setting proves that alone: which of them
// Laravel reads depends on its version, so each has to name another database or none. It guards
// against an ordinary mistake, not against code that means harm, and knows the variables of
// Laravel's own config alone. Whether the tests empty a database at all is not asked: their text does
// not tell. tree holds DatabaseFiles as they lie on the disk, ignored ones among them. project holds
// the .env of the project's own folder where the tree is another, nil otherwise: a run's tree has none
// as a rule. sets are the variables of a database that the container itself gives, which go before
// every file.
func DatabaseRefusal(profiles []string, tree, project Tree, sets []string) (string, error) {
	files := tree.Files()
	_, named := files[".env"]
	for _, cached := range cachedConfigs {
		_, ok := files[cached]
		named = named || ok
	}
	if project != nil {
		_, ok := project.Files()[".env"]
		named = named || ok
	}
	if !named && len(sets) == 0 || !slices.Contains(profiles, "php") && !slices.Contains(profiles, "laravel") {
		return "", nil
	}
	if uses, err := usesLaravel(profiles, tree); !uses || err != nil {
		return "", err
	}
	const could = "the tests could empty the database that .env names: "
	if len(sets) > 0 {
		return could + "the container itself sets " + strings.Join(sets, ", ") + ", which goes before .env and phpunit.xml; take it out of the container's settings", nil
	}
	for _, cached := range cachedConfigs {
		if link, ok := files[cached]; link {
			return could + cached + " is a link or cannot be read, so whether Laravel's config is cached is not known", nil
		} else if ok {
			return could + "with " + cached + " there they read no other settings; remove it with php artisan config:clear", nil
		}
	}
	if files[Packages] {
		return could + Packages + " is a link, and Laravel may start from the folder it leads to; run composer install in the project", nil
	}
	for _, config := range phpunitFiles(files) {
		why, err := databaseDoubt(tree, project, config)
		if why != "" || err != nil {
			return could + why, err
		}
	}
	return "", nil
}

// usesLaravel says whether a project's tests may start Laravel: the application, or a package made for
// it. What cannot be read may name it.
func usesLaravel(profiles []string, tree Tree) (bool, error) {
	files := tree.Files()
	if _, ok := files["artisan"]; ok || slices.Contains(profiles, "laravel") {
		return true, nil
	}
	for _, name := range composerFiles {
		link, ok := files[name]
		if link {
			return true, nil
		}
		if !ok {
			continue
		}
		text, err := tree.Read(name)
		if err != nil {
			return false, err
		}
		if laravel.Match(text) {
			return true, nil
		}
	}
	return false, nil
}

// phpunitFiles are the files PHPUnit may take its settings from, "" for none: which one it takes
// depends on its version.
func phpunitFiles(files map[string]bool) []string {
	if _, ok := files["phpunit.xml"]; ok {
		return []string{"phpunit.xml"}
	}
	var out []string
	for _, name := range phpunitDist {
		if _, ok := files[name]; ok {
			out = append(out, name)
		}
	}
	if !slices.Contains(out, "phpunit.xml.dist") {
		out = append(out, "")
	}
	return out
}

// databaseDoubt says why the tests are not known to use another database than .env names when
// PHPUnit reads config.
func databaseDoubt(tree, project Tree, config string) (string, error) {
	files := tree.Files()
	const name = "name a database of the tests' own in phpunit.xml: DB_DATABASE (or DB_CONNECTION=sqlite with DB_DATABASE=:memory:), with DB_URL and DATABASE_URL empty"
	phpunit := map[string]string{}
	if config == "" {
		if _, ok := files["phpunit.dist.xml"]; ok {
			return "PHPUnit before version 10 does not read phpunit.dist.xml; " + name, nil
		}
	} else {
		if files[config] {
			return config + " is a link or cannot be read, so the database it names is not known", nil
		}
		text, err := tree.Read(config)
		if err != nil {
			return "", err
		}
		if phpunit, err = phpunitValues(text); err != nil {
			return config + " cannot be read: " + err.Error(), nil
		}
	}
	// Laravel reads the file of the environment in place of .env, where there is one.
	from := ".env"
	if environment, told := envValue(phpunit["APP_ENV"]); !told {
		return "the APP_ENV of " + config + " cannot be told", nil
	} else if environment != "" {
		for file := range files {
			switch other := EnvironmentFiles + environment; {
			case file == other:
				from = file
			// This Mac finds the file under that name, and Linux does not.
			case strings.EqualFold(file, other):
				return file + " is written in another case than the APP_ENV of " + config, nil
			}
		}
	}
	theirs, err := envOf(tree, from)
	if err != nil {
		return "", err
	}
	if environment, _ := envValue(phpunit["APP_ENV"]); environment == "" {
		// The first test leaves the APP_ENV of .env behind, and the next one reads the file of that.
		environment, told := envValue(theirs["APP_ENV"])
		for file := range files {
			if other, ok := strings.CutPrefix(strings.ToLower(file), EnvironmentFiles); ok && (!told || other == strings.ToLower(environment)) {
				return "phpunit.xml sets no APP_ENV, so they may read " + file + " as well; give it an APP_ENV of testing", nil
			}
		}
	}
	unread := func(file string) string {
		return file + " is a link or cannot be read, so what it names is not known; put a file in its place, or give phpunit.xml DB_CONNECTION=sqlite, DB_DATABASE=:memory:, an APP_CONFIG_CACHE of null and empty DB_URL and DATABASE_URL"
	}
	tests := maps.Clone(theirs)
	if theirs == nil {
		tests = map[string]string{}
		for _, variable := range slices.Concat(addresses, []string{"DB_CONNECTION", "DB_DATABASE", "APP_CONFIG_CACHE"}) {
			if _, ok := phpunit[variable]; !ok {
				return unread(from), nil
			}
		}
	}
	maps.Copy(tests, phpunit)
	if folder, told := envValue(tests["APP_BASE_PATH"]); folder != "" || !told {
		return "APP_BASE_PATH is set, so Laravel starts from another folder; take it out", nil
	}
	// Laravel looks for its cached config once more after it read the file, and then where this says.
	// An empty value leads it to the folder of the project, which it fails on.
	if cache, told := envValue(tests["APP_CONFIG_CACHE"]); cache != "" || !told {
		return "APP_CONFIG_CACHE is set, and with a cached config they read no other settings; give phpunit.xml an APP_CONFIG_CACHE of null", nil
	}
	for _, at := range []struct {
		tree Tree
		file string
	}{{tree, ".env"}, {project, "the project's .env"}} {
		if at.tree == nil {
			continue
		}
		if _, ok := at.tree.Files()[".env"]; !ok {
			continue
		}
		env, err := envOf(at.tree, ".env")
		if err != nil {
			return "", err
		}
		switch why := sameDatabase(env, tests); {
		case why == "":
		case env == nil:
			return unread(at.file), nil
		default:
			return why + "; " + name, nil
		}
	}
	return "", nil
}

// envOf are the variables of a database in a .env file: none where there is no such file, and nil
// where it cannot be read.
func envOf(tree Tree, file string) (map[string]string, error) {
	link, ok := tree.Files()[file]
	switch {
	case link:
		return nil, nil
	case !ok:
		return map[string]string{}, nil
	}
	text, err := tree.Read(file)
	return envValues(string(text)), err
}

// untold stands for a value that cannot be told.
const untold = "$"

// envValue is a value as Laravel's env() gives it, "" for one that counts as none.
func envValue(value string) (_ string, told bool) {
	switch strings.ToLower(value) {
	case "", "null", "(null)", "empty", "(empty)":
		return "", true
	case "true", "(true)", "false", "(false)":
		return "", false
	}
	if n := len(value); n > 1 && value[0] == value[n-1] && (value[0] == '"' || value[0] == '\'') {
		value = value[1 : n-1]
	}
	return value, !strings.Contains(value, untold)
}

func set(values map[string]string, name, value string) {
	// Which of two counts depends on who reads them.
	if was, ok := values[name]; ok && was != value {
		value = untold
	}
	values[name] = value
}

// envValues are the variables of a database a .env file sets.
func envValues(text string) map[string]string {
	// As phpdotenv reads it: a lone \r ends a line, and a mark of the encoding is passed over.
	text = strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(strings.TrimPrefix(text, "\ufeff"))
	values := map[string]string{}
	for _, m := range envLine.FindAllStringSubmatch(text, -1) {
		set(values, m[1], m[2]+m[3]+m[4])
	}
	return values
}

// phpunitValues are the variables that a phpunit.xml sets: php/env and php/server of its root.
func phpunitValues(text []byte) (map[string]string, error) {
	values := map[string]string{}
	var within []string
	for decoder := xml.NewDecoder(bytes.NewReader(text)); ; {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			return values, nil
		}
		if err != nil {
			return nil, err
		}
		switch at := token.(type) {
		case xml.EndElement:
			within = within[:len(within)-1]
		case xml.StartElement:
			if at.Name.Space == "http://www.w3.org/2001/XInclude" {
				return nil, errors.New("it takes in another file")
			}
			within = append(within, at.Name.Local)
			if len(within) != 3 || within[1] != "php" || within[2] != "env" && within[2] != "server" {
				continue
			}
			var name, value string
			for _, a := range at.Attr {
				switch a.Name.Local {
				case "name":
					name = a.Value
				case "value":
					value = a.Value
				}
			}
			set(values, name, value)
		}
	}
}

var (
	// addresses are the variables of an address: Laravel up to 10 reads DATABASE_URL, from 11 DB_URL.
	addresses = []string{"DB_URL", "DATABASE_URL"}
	// servers are the connections of Laravel's own config whose database is no file. With sqlite
	// they are all it has; what another connection reads is not known.
	servers = []string{"mysql", "mariadb", "pgsql", "sqlsrv"}
)

// databaseName is the name a variable gives a database, in small letters and without the folder of
// a file, "" for none.
func databaseName(variable, value string) (name string, told bool) {
	name, told = envValue(value)
	if name == "" || !told {
		return "", told
	}
	if slices.Contains(addresses, variable) {
		at, err := url.Parse(name)
		if err != nil || at.Scheme == "" || at.Opaque != "" || at.Fragment != "" {
			return "", false
		}
		// A database in the query goes before the one of the path.
		if query, err := url.QueryUnescape(at.RawQuery); err != nil || strings.Contains(query, "database") {
			return "", false
		}
		if name = strings.Trim(at.Path, "/"); name == "" {
			return "", true
		}
	}
	told = plainName.MatchString(name)
	name = path.Base(strings.ToLower(strings.TrimSpace(name)))
	return name, told && strings.Trim(name, "./") != ""
}

// addressed says whether values hold an address, whose scheme goes before DB_CONNECTION.
func addressed(values map[string]string) bool {
	return slices.ContainsFunc(addresses, func(variable string) bool {
		value, told := envValue(values[variable])
		return value != "" || !told
	})
}

// sameDatabase says why the tests are not known to use another database than env names, "" when
// they are. env is nil where it cannot be read.
func sameDatabase(env, tests map[string]string) string {
	connection, told := envValue(tests["DB_CONNECTION"])
	if !told || connection != "" && connection != "sqlite" && !slices.Contains(servers, connection) {
		return "their DB_CONNECTION is none of Laravel's own, so which settings it reads is not known"
	}
	if working, told := envValue(env["DB_CONNECTION"]); told && !addressed(env) && !addressed(tests) && connection == "sqlite" && slices.Contains(servers, working) {
		// A file of its own, or in memory, whatever the server of .env has.
		return ""
	}
	variables := slices.Concat([]string{"DB_DATABASE"}, addresses)
	var working []string
	known := env != nil
	for _, variable := range variables {
		name, told := databaseName(variable, env[variable])
		known = known && told
		switch {
		case name != "":
			working = append(working, name)
		case variable == "DB_DATABASE":
			// What Laravel's own config falls back to.
			working = append(working, "laravel", "forge", "database.sqlite")
		}
	}
	for _, variable := range variables {
		name, told := databaseName(variable, tests[variable])
		switch {
		case !told:
			return "the database that their " + variable + " names cannot be told"
		case name == "" && variable == "DB_DATABASE":
			return "they have no DB_DATABASE, and which address Laravel reads depends on its version"
		case name == "" || name == memory:
		case !known:
			return "the database that .env names cannot be told, so only one in memory is surely another"
		case slices.Contains(working, name):
			return "their " + variable + " names that very one"
		}
	}
	return ""
}
