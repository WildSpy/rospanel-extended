package store

import (
	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
	"testing"
)

func TestSpeedOverrideMigration(t *testing.T) {
	s := openTestStore(t)
	plan := &model.TariffPlan{Slug: "migration", Name: "Migration", PeriodDays: 30, PriceRub: 100, Enabled: true, SpeedLimit: 10000}
	if err := s.SaveTariffPlan(plan); err != nil {
		t.Fatal(err)
	}
	want := map[int64]int{}
	for _, tc := range []struct {
		name                   string
		planID                 int64
		speed, prior, override int
	}{
		{"manual", 0, 2000, 0, 2000}, {"unlimited", 0, 0, 0, 0}, {"inherit", plan.ID, 10000, 0, 0},
		{"custom", plan.ID, 15000, 0, 15000}, {"temp", plan.ID, 512, 3000, 3000}, {"temp-plan", plan.ID, 512, 10000, 0},
	} {
		u, err := s.CreateUser(tc.name, "uuid-"+tc.name, "pw", "token-"+tc.name, 0, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		if err = s.SetUserPlan(u.ID, tc.planID, false); err != nil {
			t.Fatal(err)
		}
		if err = s.SetUserSpeedLimit(u.ID, tc.speed); err != nil {
			t.Fatal(err)
		}
		if tc.prior > 0 {
			if err = s.SetAbuseMeasure(u.ID, model.AbuseActionThrottle, 2000000000, tc.prior); err != nil {
				t.Fatal(err)
			}
		}
		want[u.ID] = tc.override
	}
	if _, err := s.db.Exec("ALTER TABLE users DROP COLUMN speed_override"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err := s.db.Exec("DELETE FROM schema_migrations WHERE version='0169_speed_override.sql'"); err != nil {
			t.Fatal(err)
		}
		if err := s.migrate(); err != nil {
			t.Fatal(err)
		}
		for id, v := range want {
			u, err := s.GetUser(id)
			if err != nil {
				t.Fatal(err)
			}
			if u.SpeedOverride != v || (u.AbuseAction == model.AbuseActionThrottle && u.SpeedLimit != 512) {
				t.Errorf("user %d override=%d want %d speed=%d", id, u.SpeedOverride, v, u.SpeedLimit)
			}
		}
	}
}
