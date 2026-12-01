package main

// The agy rows' model pick (the live tier's pure half): this file carries no build tag, so its test runs in
// `go test ./...`.

import "strings"

// agyModel is the model the agy rows start: CONF_AGY_MODEL when set, else agy's own list's first slug that ends in
// "-low" (its cheap variant), else the list's last row. model is "" and why names the failure when there is no list
// (the read failed, or it named no model): the rows SKIP with it.
func agyModel(env func(string) string, models func() ([]string, error)) (model, why string) {
	if m := env("CONF_AGY_MODEL"); m != "" {
		return m, ""
	}
	slugs, err := models()
	if err != nil {
		return "", "agy models: " + err.Error()
	}
	if len(slugs) == 0 {
		return "", "agy models lists no model"
	}
	for _, s := range slugs {
		if strings.HasSuffix(s, "-low") {
			return s, ""
		}
	}
	return slugs[len(slugs)-1], ""
}
