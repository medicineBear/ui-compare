// Package capture supplies fixed, read-only probes for the dedicated Edge
// connection. No script is served to the desktop WebView.
package capture

import _ "embed"

//go:embed scripts/discover.js
var Discover string

//go:embed scripts/owner.js
var Owner string

//go:embed scripts/empty.js
var Empty string

// Summary omits labels, keys, selectors and document text inside the renderer.
var Summary = "(" + Discover + ")(null, true)"

//go:embed scripts/dialog.js
var Dialog string

//go:embed scripts/locate.js
var Locate string

//go:embed scripts/picker.js
var Picker string

//go:embed scripts/preserve.js
var Preserve string

//go:embed scripts/ready.js
var Ready string
