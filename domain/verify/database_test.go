package verify_test

import (
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/verify"
)

func TestTestsThatCouldEmptyTheDatabaseAreRefused(t *testing.T) {
	t.Parallel()
	const uses = "<?php\nclass A { use RefreshDatabase; }\n"
	env := map[string]string{".env": "DB_DATABASE=shop\n", "tests/Feature/ATest.php": uses}
	for name, c := range map[string]struct {
		files    map[string]string
		profiles []string
		refused  bool
	}{
		"nothing names a database": {refused: true},
		"the laravel layer alone":  {profiles: []string{"generic", "laravel"}, refused: true},
		"not PHP":                  {profiles: []string{"generic", "go"}},
		"no .env":                  {files: map[string]string{".env": ""}},
		"no test rebuilds":         {files: map[string]string{"tests/Feature/ATest.php": "<?php\n"}},
		"migrate:fresh":            {files: map[string]string{"tests/Feature/ATest.php": "<?php $this->artisan('migrate:fresh');"}, refused: true},
		"phpunit.xml names one":    {files: map[string]string{"phpunit.xml": `<env name="DB_DATABASE" value="shop_test"/>`}},
		"sqlite in the dist file":  {files: map[string]string{"phpunit.xml.dist": `<env name="DB_CONNECTION" value="sqlite"/>`}},
		"another connection":       {files: map[string]string{"phpunit.xml": `<env name="DB_CONNECTION" value="mysql"/>`}, refused: true},
		"commented out":            {files: map[string]string{"phpunit.xml": "<!--\n<env name=\"DB_DATABASE\" value=\"t\"/>\n-->"}, refused: true},
		"the dist file is not read beside the other": {files: map[string]string{"phpunit.xml": "<phpunit/>", "phpunit.xml.dist": `<env name="DB_DATABASE" value="t"/>`}, refused: true},
		"the same name in phpunit.xml":               {files: map[string]string{"phpunit.xml": `<env name="DB_DATABASE" value="shop"/>`}, refused: true},
		"no name in phpunit.xml":                     {files: map[string]string{"phpunit.xml": `<env name="DB_DATABASE" value=""/>`}, refused: true},
		"the same in another case":                   {files: map[string]string{".env.testing": "DB_DATABASE=\"Shop\" # t\n"}, refused: true},
		".env copied":                                {files: map[string]string{".env.testing": "DB_DATABASE=shop\n"}, refused: true},
		"a name made of a variable":                  {files: map[string]string{".env.testing": "DB_DATABASE=${APP_NAME}\n"}, refused: true},
		"an address wins over the name":              {files: map[string]string{".env": "DB_DATABASE=shop\nDB_URL=mysql://db/shop\n", "phpunit.xml": `<env name="DB_DATABASE" value="shop_test"/>`}, refused: true},
		"an address of its own":                      {files: map[string]string{".env": "DB_URL=mysql://db/shop\n", "phpunit.xml": `<env value="mysql://db/shop_test" name="DB_URL"/>`}},
		"an address over sqlite":                     {files: map[string]string{".env": "DB_URL=mysql://db/shop\n", "phpunit.xml": `<env name="DB_CONNECTION" value="sqlite"/>`}, refused: true},
		"phpunit.xml over .env.testing":              {files: map[string]string{".env.testing": "DB_DATABASE=shop_test\n", "phpunit.xml": `<server name="DB_DATABASE" value="shop"/>`}, refused: true},
		".env.testing names one":                     {files: map[string]string{".env.testing": "DB_DATABASE=shop_test\n"}},
		".env.testing with sqlite":                   {files: map[string]string{".env.testing": "DB_CONNECTION=sqlite\n"}},
		".env.testing names none":                    {files: map[string]string{".env.testing": "# DB_DATABASE=t\nDB_DATABASE=\nAPP_KEY=x\n"}, refused: true},
	} {
		files := map[string]string{}
		for _, list := range []map[string]string{env, c.files} {
			for file, content := range list {
				files[file] = content
			}
		}
		if name == "no .env" {
			delete(files, ".env")
		}
		profiles := c.profiles
		if profiles == nil {
			profiles = []string{"generic", "php"}
		}
		why, err := verify.DatabaseRefusal(profiles, &project{files: files})
		if err != nil || (why != "") != c.refused || why != "" && !strings.Contains(why, "name one there") {
			t.Errorf("%s: %q %v", name, why, err)
		}
	}
}
