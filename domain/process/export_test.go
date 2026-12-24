package process

import "io/fs"

// EmbeddedTexts are the texts built into Reel, by their names under defaults/.
func EmbeddedTexts() (map[string]string, error) {
	out := map[string]string{}
	for _, dir := range []string{"instructions", "forms", "depths"} {
		entries, err := fs.ReadDir(defaults, "defaults/"+dir)
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			out[dir+"/"+e.Name()] = string(defaultText(dir + "/" + e.Name()))
		}
	}
	return out, nil
}

// VersionOf names a route as Build does.
var VersionOf = version
