package docs

import _ "embed"

//go:embed wiki/guias-api/api-call.md
var CallGuide string

//go:embed wiki/guias-api/discador-externo.md
var ExternalDialerGuide string
