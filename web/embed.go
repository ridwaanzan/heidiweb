package web

import "embed"

// Assets embeds all .tmpl templates and static CSS/JS files into the compiled Go binary.
//
//go:embed templates/layouts/*.tmpl templates/pages/*.tmpl templates/partials/*.tmpl templates/components/*.tmpl static/css/* static/js/*
var Assets embed.FS
