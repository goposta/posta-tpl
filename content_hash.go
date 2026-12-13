// SPDX-License-Identifier: Apache-2.0

package postatpl

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
)

// contentHashPrefix names the canonical form; a server hash with another prefix is never compared.
const contentHashPrefix = "v1:"

// ContentHash equals the server's content_hash for a version with the same stylesheet and localizations.
func (t *LocalTemplate) ContentHash() string {
	var b strings.Builder
	b.WriteString("posta-template-content-v1\n")
	field := func(name, value string) {
		value = normText(value)
		fmt.Fprintf(&b, "%s %d\n%s\n", name, len(value), value)
	}
	field("stylesheet", t.Meta.Stylesheet)
	for _, lang := range t.Languages() {
		l := t.Localizations[lang]
		field("language", lang)
		field("subject", l.Subject)
		field("html", l.HTML)
		field("text", l.Text)
	}
	sum := sha256.Sum256([]byte(b.String()))
	return contentHashPrefix + hex.EncodeToString(sum[:])
}
