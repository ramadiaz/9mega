package feature_test

import (
	"testing"

	"app/models"
)

func TestSettingsDefaults(t *testing.T) {
	signedIn(t).GetJSON("/api/settings").AssertOK().AssertJSON(map[string]any{
		"routingStrategy":    "most-free",
		"reserveBytes":       0,
		"excludedAccountIds": []string{},
	})
}

func TestSettingsPersist(t *testing.T) {
	client := signedIn(t)

	want := map[string]any{
		"routingStrategy":    "round-robin",
		"reserveBytes":       5368709120,
		"excludedAccountIds": []string{"abc", "def"},
	}

	client.PutJSON("/api/settings", map[string]any{
		"routingStrategy":    "round-robin",
		"reserveBytes":       5368709120,
		"excludedAccountIds": []string{"abc", "abc", "", "def"},
	}).AssertOK().AssertJSON(want)

	client.GetJSON("/api/settings").AssertOK().AssertJSON(want)

	client.PutJSON("/api/settings", map[string]any{"routingStrategy": "fill-first", "reserveBytes": 1}).AssertOK().
		AssertJSON(map[string]any{"routingStrategy": "fill-first", "reserveBytes": 1, "excludedAccountIds": []string{}})

	client.AssertDatabaseCount("app_settings", 1)

	stored, err := models.LoadSettings(client.Context())
	if err != nil || stored.RoutingStrategy != "fill-first" || stored.ReserveBytes != 1 {
		t.Fatalf("stored settings = %+v, %v", stored, err)
	}
}

func TestSettingsValidation(t *testing.T) {
	client := signedIn(t)

	cases := []struct {
		name string
		body map[string]any
		want string
	}{
		{"unknown strategy", map[string]any{"routingStrategy": "acak", "reserveBytes": 0}, "Strategi routing tidak dikenal"},
		{"missing strategy", map[string]any{"reserveBytes": 0}, "Strategi routing tidak dikenal"},
		{"negative reserve", map[string]any{"routingStrategy": "most-free", "reserveBytes": -1}, "Ruang cadangan tidak boleh negatif"},
	}

	for _, c := range cases {
		client.PutJSON("/api/settings", c.body).AssertUnprocessable().AssertJSON(map[string]string{"message": c.want})
	}

	client.AssertDatabaseCount("app_settings", 0)
}
