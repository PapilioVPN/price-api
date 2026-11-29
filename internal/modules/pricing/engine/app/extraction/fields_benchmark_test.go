package extraction

import (
	"encoding/json"
	"testing"
)

func BenchmarkSelectedInteger(b *testing.B) {
	text := "۹٬۰۰۷٬۱۹۹٬۲۵۴٬۷۴۰٬۹۹۳"
	b.Run("encoded", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			raw, err := json.Marshal(text)
			if err != nil {
				b.Fatal(err)
			}
			if _, err := integer(raw); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("selected", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			// Raw is still retained, with exactly the same encoding as before.
			if _, err := json.Marshal(text); err != nil {
				b.Fatal(err)
			}
			if _, err := selectedInteger(text); err != nil {
				b.Fatal(err)
			}
		}
	})
}
