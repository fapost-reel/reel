package verify_test

import (
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/verify"
)

func TestTestsThatCouldEmptyTheDatabaseAreRefused(t *testing.T) {
	t.Parallel()
	const laravel = `{"require": {"laravel/framework": "^11.0"}}`
	// Laravel reads .env.testing only where phpunit.xml sets the environment so.
	const testing = `<env name="APP_ENV" value="testing"/>`
	const memory = `<env name="DB_CONNECTION" value="sqlite"/><env name="DB_DATABASE" value=":memory:"/>`
	const addressed = `<env name="DB_URL" value="mysql://db/shop_test"/><env name="DATABASE_URL" value="mysql://db/shop_test"/>`
	env := map[string]string{".env": "DB_CONNECTION=mysql\nDB_DATABASE=shop\n", "composer.json": laravel}
	for name, c := range map[string]struct {
		files    map[string]string
		profiles []string
		refused  bool
	}{
		"nothing names a database":                   {refused: true},
		"the laravel layer alone":                    {profiles: []string{"generic", "laravel"}, refused: true},
		"not PHP":                                    {profiles: []string{"generic", "go"}},
		"PHP without Laravel":                        {files: map[string]string{"composer.json": `{"require": {"symfony/console": "^7.0"}}`}},
		"artisan alone":                              {files: map[string]string{"composer.json": "{}", "artisan": "#!/usr/bin/env php\n"}, refused: true},
		"the lock names Laravel":                     {files: map[string]string{"composer.json": "{}", "composer.lock": `{"packages": [{"name": "illuminate/database"}]}`}, refused: true},
		"a package for Laravel":                      {files: map[string]string{"composer.json": `{"require-dev": {"orchestra\/testbench": "^9.0"}}`}, refused: true},
		"no .env":                                    {files: map[string]string{".env": ""}},
		"phpunit.xml names one":                      {files: map[string]string{"phpunit.xml": `<env name="DB_DATABASE" value="shop_test"/>`}},
		"sqlite in the dist file":                    {files: map[string]string{"phpunit.xml.dist": `<env name="DB_CONNECTION" value="sqlite"/>`}},
		"another connection":                         {files: map[string]string{"phpunit.xml": `<env name="DB_CONNECTION" value="mysql"/>`}, refused: true},
		"commented out":                              {files: map[string]string{"phpunit.xml": "<!--\n<env name=\"DB_DATABASE\" value=\"t\"/>\n-->"}, refused: true},
		"the dist file is not read beside the other": {files: map[string]string{"phpunit.xml": "<phpunit/>", "phpunit.xml.dist": `<env name="DB_DATABASE" value="t"/>`}, refused: true},
		"the same name in phpunit.xml":               {files: map[string]string{"phpunit.xml": `<env name="DB_DATABASE" value="shop"/>`}, refused: true},
		"no name in phpunit.xml":                     {files: map[string]string{"phpunit.xml": `<env name="DB_DATABASE" value=""/>`}, refused: true},
		"the same in another case":                   {files: map[string]string{"phpunit.xml": testing, ".env.testing": "DB_DATABASE=\"Shop\" # t\n"}, refused: true},
		"an address of the same name":                {files: map[string]string{"phpunit.xml": testing, ".env.testing": "DB_URL=mysql://root:x@mysql/shop?a=b\n"}, refused: true},
		"two addresses, another user":                {files: map[string]string{".env": "DB_URL=mysql://a@db/shop\n", "phpunit.xml": testing, ".env.testing": "DB_URL=mysql://b@db/shop\n"}, refused: true},
		"an emptied address":                         {files: map[string]string{".env": "DB_URL=mysql://a@db/shop\n", "phpunit.xml": `<env name="DB_URL" value=""/><env name="DB_DATABASE" value="shop"/>`}, refused: true},
		"an emptied address, own name":               {files: map[string]string{".env": "DB_URL=mysql://a@db/shop\n", "phpunit.xml": `<env name="DB_URL" value=""/><env name="DB_DATABASE" value="shop_test"/>`}},
		"an address with no name":                    {files: map[string]string{"phpunit.xml": `<env name="DB_URL" value="mysql://db"/>`}, refused: true},
		".env made of a variable":                    {files: map[string]string{".env": "APP=shop\nDB_DATABASE=${APP}\n", "phpunit.xml": testing, ".env.testing": "DB_DATABASE=shop\n"}, refused: true},
		".env names none":                            {files: map[string]string{".env": "APP_KEY=x\n", "phpunit.xml": `<env name="DB_DATABASE" value="laravel"/>`}, refused: true},
		"named twice":                                {files: map[string]string{"phpunit.xml": `<server name="DB_DATABASE" value="shop"/><env name="DB_DATABASE" value="shop_test"/>`}, refused: true},
		".env.testing nobody reads":                  {files: map[string]string{".env.testing": "DB_DATABASE=shop_test\n"}, refused: true},
		"sqlite over sqlite":                         {files: map[string]string{".env": "DB_CONNECTION=sqlite\n", "phpunit.xml": `<env name="DB_CONNECTION" value="sqlite"/>`}, refused: true},
		"sqlite in memory over sqlite":               {files: map[string]string{".env": "DB_CONNECTION=sqlite\n", "phpunit.xml": `<env name="DB_CONNECTION" value="sqlite"/><env name="DB_DATABASE" value=":memory:"/>`}},
		"a cached config":                            {files: map[string]string{"phpunit.xml": `<env name="DB_DATABASE" value="shop_test"/>`, "bootstrap/cache/config.php": "<?php\n"}, refused: true},
		".env copied":                                {files: map[string]string{"phpunit.xml": testing, ".env.testing": "DB_DATABASE=shop\n"}, refused: true},
		"a name made of a variable":                  {files: map[string]string{"phpunit.xml": testing, ".env.testing": "DB_DATABASE=${APP_NAME}\n"}, refused: true},
		"an address wins over the name":              {files: map[string]string{".env": "DB_DATABASE=shop\nDB_URL=mysql://db/shop\n", "phpunit.xml": `<env name="DB_DATABASE" value="shop_test"/>`}, refused: true},
		"an address of its own and no name":          {files: map[string]string{".env": "DB_URL=mysql://db/shop\n", "phpunit.xml": `<env value="mysql://db/shop_test" name="DB_URL"/>`}, refused: true},
		"an address over sqlite":                     {files: map[string]string{".env": "DB_URL=mysql://db/shop\n", "phpunit.xml": `<env name="DB_CONNECTION" value="sqlite"/>`}, refused: true},
		"phpunit.xml over .env.testing":              {files: map[string]string{".env.testing": "DB_DATABASE=shop_test\n", "phpunit.xml": testing + `<server name="DB_DATABASE" value="shop"/>`}, refused: true},
		".env.testing names one":                     {files: map[string]string{"phpunit.xml": testing, ".env.testing": "DB_DATABASE=shop_test\n"}},
		".env.testing with sqlite":                   {files: map[string]string{"phpunit.xml": testing, ".env.testing": "DB_CONNECTION=sqlite\n"}},
		".env.testing names none":                    {files: map[string]string{"phpunit.xml": testing, ".env.testing": "# DB_DATABASE=t\nDB_DATABASE=\nAPP_KEY=x\n"}, refused: true},

		// Laravel up to 10 reads DATABASE_URL alone, and from 11 on DB_URL alone.
		"an address only Laravel 10 reads":     {files: map[string]string{"phpunit.xml": `<env name="DATABASE_URL" value="mysql://r@mysql/shop_test"/>`}, refused: true},
		"an address only Laravel 11 reads":     {files: map[string]string{"phpunit.xml": `<env name="DB_URL" value="mysql://r@mysql/shop_test"/>`}, refused: true},
		"both addresses and no name":           {files: map[string]string{"phpunit.xml": addressed}, refused: true},
		"both addresses and a name":            {files: map[string]string{"phpunit.xml": addressed + `<env name="DB_DATABASE" value="shop_test"/>`}},
		"a name, and one address of .env left": {files: map[string]string{".env": "DB_DATABASE=shop\nDATABASE_URL=mysql://db/shop\n", "phpunit.xml": `<env name="DB_URL" value=""/><env name="DB_DATABASE" value="shop_test"/>`}, refused: true},
		"an address of null":                   {files: map[string]string{"phpunit.xml": `<env name="DB_URL" value="null"/>`}, refused: true},
		"an address of (NULL), own name":       {files: map[string]string{".env": "DB_DATABASE=shop\nDB_URL=mysql://db/shop\n", "phpunit.xml": `<env name="DB_URL" value="(NULL)"/><env name="DB_DATABASE" value="shop_test"/>`}},
		"an address of empty, sqlite":          {files: map[string]string{"phpunit.xml": `<env name="DB_URL" value="empty"/><env name="DB_CONNECTION" value="sqlite"/>`}},
		"null in .env":                         {files: map[string]string{".env": "DB_DATABASE=shop\nDB_URL=null\n", "phpunit.xml": `<env name="DB_DATABASE" value="shop_test"/>`}},
		"a name of (empty)":                    {files: map[string]string{"phpunit.xml": `<env name="DB_DATABASE" value="(empty)"/>`}, refused: true},
		"a name of null":                       {files: map[string]string{"phpunit.xml": `<env name="DB_DATABASE" value="null"/>`}, refused: true},
		"a name of true":                       {files: map[string]string{"phpunit.xml": `<env name="DB_DATABASE" value="true"/>`}, refused: true},
		"a name in quotes":                     {files: map[string]string{"phpunit.xml": `<env name="DB_DATABASE" value="'shop'"/>`}, refused: true},
		"the query of an address names it":     {files: map[string]string{"phpunit.xml": `<env name="DB_DATABASE" value="shop_test"/><env name="DB_URL" value="mysql://db/shop_test?d%61tabase=shop"/>`}, refused: true},
		"an address with no scheme":            {files: map[string]string{"phpunit.xml": `<env name="DB_DATABASE" value="shop_test"/><env name="DB_URL" value="db/shop_test"/>`}, refused: true},
		"an address over sqlite in memory":     {files: map[string]string{".env": "DB_DATABASE=shop\nDATABASE_URL=mysql://db/shop\n", "phpunit.xml": memory}, refused: true},
		".env names none, a default address":   {files: map[string]string{".env": "DB_URL=mysql://db/shop\n", "phpunit.xml": `<env name="DB_URL" value=""/><env name="DB_DATABASE" value="forge"/>`}, refused: true},

		"a connection of the project's own":         {files: map[string]string{"phpunit.xml": `<env name="DB_CONNECTION" value="testing"/><env name="DB_DATABASE" value="shop_test"/>`}, refused: true},
		"sqlite over a connection of its own":       {files: map[string]string{".env": "DB_CONNECTION=local\nDB_DATABASE=shop\n", "phpunit.xml": `<env name="DB_CONNECTION" value="sqlite"/>`}, refused: true},
		"sqlite over a connection that is not told": {files: map[string]string{".env": "DB_DATABASE=shop\n", "phpunit.xml": `<env name="DB_CONNECTION" value="sqlite"/>`}, refused: true},

		// PHPUnit reads php/env and php/server, and nothing else of these names.
		"outside php":                      {files: map[string]string{"phpunit.xml": `<phpunit><env name="DB_DATABASE" value="shop_test"/></phpunit>`}, refused: true},
		"an entity":                        {files: map[string]string{"phpunit.xml": `<env name="DB_DATABASE" value="&#115;hop"/>`}, refused: true},
		"a bracket in a value":             {files: map[string]string{"phpunit.xml": `<env name="DB_DATABASE" value="shop_test"/><env value="mysql://a>b@db/shop" name="DB_URL"/>`}, refused: true},
		"no XML":                           {files: map[string]string{"phpunit.xml": `<phpunit><php><env name="DB_DATABASE" value="shop_test"/>`}, refused: true},
		"another file put in":              {files: map[string]string{"phpunit.xml": `<phpunit xmlns:xi="http://www.w3.org/2001/XInclude"><xi:include href="db.xml"/><php><env name="DB_DATABASE" value="shop_test"/></php></phpunit>`}, refused: true},
		"phpunit.dist.xml alone":           {files: map[string]string{"phpunit.dist.xml": memory}, refused: true},
		"both dist files":                  {files: map[string]string{"phpunit.dist.xml": memory, "phpunit.xml.dist": `<env name="DB_DATABASE" value="shop_test"/>`}},
		"one of both dist files":           {files: map[string]string{"phpunit.dist.xml": memory, "phpunit.xml.dist": "<phpunit/>"}, refused: true},
		"the dist file beside phpunit.xml": {files: map[string]string{"phpunit.dist.xml": "<phpunit/>", "phpunit.xml": memory}},

		"the file of another environment":  {files: map[string]string{".env.ci": "DB_URL=mysql://db/shop\n", "phpunit.xml": `<env name="APP_ENV" value="ci"/><env name="DB_DATABASE" value="shop_test"/>`}, refused: true},
		"the file of its environment":      {files: map[string]string{".env.ci": "DB_DATABASE=shop_ci\n", "phpunit.xml": `<env name="APP_ENV" value="ci"/>`}},
		"an environment without a file":    {files: map[string]string{"phpunit.xml": `<env name="APP_ENV" value="ci"/><env name="DB_DATABASE" value="shop_test"/>`}},
		"an environment that is not told":  {files: map[string]string{"phpunit.xml": `<env name="APP_ENV" value="a"/><server name="APP_ENV" value="b"/><env name="DB_DATABASE" value="shop_test"/>`}, refused: true},
		"the environment in another case":  {files: map[string]string{".env.testing": "DB_URL=mysql://db/shop\n", "phpunit.xml": `<env name="APP_ENV" value="Testing"/><env name="DB_DATABASE" value="shop_test"/>`}, refused: true},
		"sqlite over an address of sqlite": {files: map[string]string{".env": "DB_CONNECTION=mysql\nDB_URL=sqlite:///w/database/database.sqlite\n", "phpunit.xml": `<env name="DB_CONNECTION" value="sqlite"/><env name="DB_URL" value=""/>`}, refused: true},
		"a quoted name of a variable":      {files: map[string]string{".env": "'DB_DATABASE'=shop\n", "phpunit.xml": `<env name="DB_DATABASE" value="shop"/>`}, refused: true},

		// phpdotenv takes a lone \r for the end of a line, and a mark of the encoding for nothing.
		"a line that ends in \\r":          {files: map[string]string{".env": "APP_NAME=x\rDB_DATABASE=shop\rA=b", "phpunit.xml": `<env name="DB_DATABASE" value="shop"/>`}, refused: true},
		"a name after \\r":                 {files: map[string]string{"phpunit.xml": testing, ".env.testing": "DB_DATABASE=shop_test\nA=b\rDB_DATABASE=shop\n"}, refused: true},
		"a mark of the encoding":           {files: map[string]string{".env": "\ufeffDB_DATABASE=shop\n", "phpunit.xml": `<env name="DB_DATABASE" value="shop"/>`}, refused: true},
		"lines that end in \\r\\n":         {files: map[string]string{".env": "A=b\r\nDB_DATABASE=shop\r\n", "phpunit.xml": `<env name="DB_DATABASE" value="shop_test"/>`}},
		"a cached config of the tests":     {files: map[string]string{"phpunit.xml": `<env name="APP_CONFIG_CACHE" value="storage/config.php"/><env name="DB_DATABASE" value="shop_test"/>`}, refused: true},
		"a cached config of .env":          {files: map[string]string{".env": "DB_DATABASE=shop\nAPP_CONFIG_CACHE=storage/config.php\n", "phpunit.xml": `<env name="DB_DATABASE" value="shop_test"/>`}, refused: true},
		"a cached config of .env.testing":  {files: map[string]string{".env.testing": "APP_CONFIG_CACHE=storage/config.php\n", "phpunit.xml": testing + `<env name="DB_DATABASE" value="shop_test"/>`}, refused: true},
		"a cached config of .env, emptied": {files: map[string]string{".env": "DB_DATABASE=shop\nAPP_CONFIG_CACHE=storage/config.php\n", "phpunit.xml": `<env name="APP_CONFIG_CACHE" value="null"/><env name="DB_DATABASE" value="shop_test"/>`}},
		// From 10 on a folder .laravel stands in for bootstrap.
		"a cached config of .laravel": {files: map[string]string{".laravel/cache/config.php": "<?php\n", "phpunit.xml": testing + memory}, refused: true},
		// What the first test read of .env leads the next one.
		"the environment of .env":          {files: map[string]string{".env": "APP_ENV=local\nDB_DATABASE=shop\n", ".env.local": "DB_URL=mysql://db/shop\n", "phpunit.xml": `<env name="DB_DATABASE" value="shop_test"/>`}, refused: true},
		"the environment of .env, no file": {files: map[string]string{".env": "APP_ENV=local\nDB_DATABASE=shop\n", "phpunit.xml": `<env name="DB_DATABASE" value="shop_test"/>`}},
		"the environment of .env, own":     {files: map[string]string{".env": "APP_ENV=local\nDB_DATABASE=shop\n", ".env.local": "DB_URL=mysql://db/shop\n", "phpunit.xml": testing + `<env name="DB_DATABASE" value="shop_test"/>`}},
		"an environment of .env not told":  {files: map[string]string{".env": "APP_ENV=${X}\nDB_DATABASE=shop\n", ".env.local": "DB_URL=mysql://db/shop\n", "phpunit.xml": `<env name="DB_DATABASE" value="shop_test"/>`}, refused: true},
		"another folder":                   {files: map[string]string{"phpunit.xml": testing + memory + `<env name="APP_BASE_PATH" value="/w/other"/>`}, refused: true},
		"another folder in .env":           {files: map[string]string{".env": "DB_DATABASE=shop\nAPP_BASE_PATH=/w/other\n", "phpunit.xml": testing + memory}, refused: true},
		"the stock files of Laravel 12":    {files: map[string]string{"phpunit.xml": testing + memory + `<env name="DB_URL" value=""/>`}},
	} {
		files := map[string]string{}
		for _, list := range []map[string]string{env, c.files} {
			for file, content := range list {
				files[file] = phpunitXML(file, content)
			}
		}
		if name == "no .env" {
			delete(files, ".env")
		}
		profiles := c.profiles
		if profiles == nil {
			profiles = []string{"generic", "php"}
		}
		why, err := verify.DatabaseRefusal(profiles, &project{files: files}, nil, nil)
		if err != nil || (why != "") != c.refused || why != "" && !strings.Contains(why, "could empty the database") {
			t.Errorf("%s: %q %v", name, why, err)
		}
	}
}

// phpunitXML puts bare settings of a phpunit.xml where PHPUnit reads them.
func phpunitXML(file, content string) string {
	if !strings.HasPrefix(file, "phpunit.") || strings.HasPrefix(content, "<phpunit") {
		return content
	}
	return `<?xml version="1.0" encoding="UTF-8"?>` + "\n<phpunit><php>\n" + content + "\n</php></phpunit>\n"
}

// What a link leads to is not read, so nothing is known of the database it names. The words say so,
// and send nobody to a setting that is there already.
func TestALinkedFileIsNoProofOfAnotherDatabase(t *testing.T) {
	t.Parallel()
	const named = `<env name="APP_ENV" value="testing"/><env name="DB_DATABASE" value="shop_test"/>`
	const memory = `<env name="DB_CONNECTION" value="sqlite"/><env name="DB_DATABASE" value=":memory:"/><env name="DB_URL" value=""/><env name="DATABASE_URL" value="null"/><env name="APP_CONFIG_CACHE" value="null"/>`
	for name, c := range map[string]struct {
		link, phpunit, want string
	}{
		".env":                     {".env", named, ".env is a link"},
		".env.testing":             {".env.testing", named, ".env.testing is a link"},
		"phpunit.xml":              {"phpunit.xml", named, "phpunit.xml is a link"},
		"composer.json":            {"composer.json", "", "their"},
		"a cached config":          {"bootstrap/cache/config.php", named, "bootstrap/cache/config.php is a link"},
		".env, tests in memory":    {".env", memory, ""},
		"vendor":                   {"vendor", memory, "vendor is a link"},
		".env, a cache not told":   {".env", strings.Replace(memory, "APP_CONFIG_CACHE", "OTHER", 1), ".env is a link"},
		".env, the test in memory": {".env", `<env name="DB_DATABASE" value=":memory:"/>`, ".env is a link"},
	} {
		files := map[string]string{
			".env": "DB_DATABASE=shop\n", ".env.testing": "DB_DATABASE=shop_test\n", "artisan": "",
			"phpunit.xml": phpunitXML("phpunit.xml", c.phpunit),
		}
		if c.link == "composer.json" {
			delete(files, "artisan")
		}
		if _, ok := files[c.link]; !ok {
			files[c.link] = ""
		}
		why, err := verify.DatabaseRefusal([]string{"php"}, &project{files: files, links: []string{c.link}}, nil, nil)
		if err != nil || (why == "") != (c.want == "") || !strings.Contains(why, c.want) {
			t.Errorf("%s: %q %v", name, why, err)
		}
	}
}

// A run's tree has no .env as a rule: what the tests must not touch is named in the project's folder.
func TestATreeWithoutEnvIsHeldAgainstTheProjects(t *testing.T) {
	t.Parallel()
	const testing = `<env name="APP_ENV" value="testing"/>`
	const own = `<env name="DB_DATABASE" value="shop_test"/>`
	for name, c := range map[string]struct {
		files, project map[string]string
		linked         bool
		sets           []string
		want           string
	}{
		"nobody names a database":    {},
		"a cached config, no .env":   {files: map[string]string{"bootstrap/cache/config.php": "<?php\n", "phpunit.xml": own}, want: "php artisan config:clear"},
		"the container names it":     {sets: []string{"DB_DATABASE"}, files: map[string]string{"phpunit.xml": own}, want: "the container itself sets DB_DATABASE"},
		"the project's .env copied":  {files: map[string]string{"phpunit.xml": testing, ".env.testing": "DB_DATABASE=shop\n"}, project: map[string]string{".env": "DB_DATABASE=shop\n"}, want: "names that very one"},
		"the tests name none":        {project: map[string]string{".env": "DB_DATABASE=shop\n"}, want: "they have no DB_DATABASE"},
		"the tests name their own":   {files: map[string]string{"phpunit.xml": own}, project: map[string]string{".env": "DB_DATABASE=shop\n"}},
		"another in each .env":       {files: map[string]string{".env": "DB_DATABASE=other\n", "phpunit.xml": own}, project: map[string]string{".env": "DB_DATABASE=shop_test\n"}, want: "names that very one"},
		"a linked .env":              {files: map[string]string{"phpunit.xml": own}, project: map[string]string{".env": ""}, linked: true, want: "the project's .env is a link"},
		"a linked .env, in memory":   {files: map[string]string{"phpunit.xml": `<env name="DB_DATABASE" value=":memory:"/>`}, project: map[string]string{".env": ""}, linked: true},
		"a project without one":      {files: map[string]string{".env": "DB_DATABASE=shop\n", "phpunit.xml": own}, project: map[string]string{"a": ""}},
		"sqlite, the server is that": {files: map[string]string{"phpunit.xml": `<env name="DB_CONNECTION" value="sqlite"/>`}, project: map[string]string{".env": "DB_CONNECTION=mysql\nDB_DATABASE=shop\n"}},
	} {
		tree := &project{files: map[string]string{"artisan": ""}}
		for file, content := range c.files {
			tree.files[file] = phpunitXML(file, content)
		}
		var of verify.Tree
		if c.project != nil {
			p := &project{files: c.project}
			if c.linked {
				p.links = []string{".env"}
			}
			of = p
		}
		why, err := verify.DatabaseRefusal([]string{"php"}, tree, of, c.sets)
		if err != nil || (why == "") != (c.want == "") || !strings.Contains(why, c.want) {
			t.Errorf("%s: %q %v", name, why, err)
		}
	}
}
