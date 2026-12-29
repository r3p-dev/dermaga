package deploy

import (
	"reflect"
	"testing"

	"dermaga/internal/quadlet"
	"dermaga/internal/store"
)

// NET-1, NET-3, APP-12: the release spec carries the service-name alias and the release's own start command.
func TestContainerSpecForAliasAndCommand_NET1_APP12(t *testing.T) {
	cmd := `osrm-routed --algorithm ch "/data/bandung raya.osrm"`
	rc := RuntimeConfig{Port: 5000, Command: &cmd, HealthType: "none"}

	spec := ContainerSpecFor(&store.App{Name: "osrm", UnitName: "osrm"}, 3, "img", rc, "")
	if spec.NetworkAlias != "osrm" {
		t.Errorf("alias = %q, want osrm", spec.NetworkAlias)
	}
	want := []string{"osrm-routed", "--algorithm", "ch", "/data/bandung raya.osrm"}
	if !reflect.DeepEqual(spec.Command, want) {
		t.Errorf("command = %q, want %q", spec.Command, want)
	}
	if err := quadlet.ValidateContainerSpec(spec); err != nil {
		t.Errorf("spec does not validate: %v", err)
	}

	// An existing app whose name collides (NET-3) gets no alias, and still validates.
	old := ContainerSpecFor(&store.App{Name: "db-old", UnitName: "db-old"}, 1, "img", RuntimeConfig{Port: 80, HealthType: "none"}, "")
	if old.NetworkAlias != "" || old.Command != nil {
		t.Errorf("colliding name: alias %q command %q, want none", old.NetworkAlias, old.Command)
	}
	if err := quadlet.ValidateContainerSpec(old); err != nil {
		t.Errorf("colliding-name spec does not validate: %v", err)
	}
}

// VOL-8: a read-only attachment reaches the unit as a read-only mount.
func TestVolumeMountsCarryReadOnly_VOL8(t *testing.T) {
	got := VolumeMounts([]store.AppVolume{
		{VolumeName: "tiles", MountPath: "/app/public/tiles", ReadOnly: true},
		{VolumeName: "uploads", MountPath: "/app/storage/uploads"},
	})
	want := []quadlet.VolumeMount{
		{VolumeName: "tiles", MountPath: "/app/public/tiles", ReadOnly: true},
		{VolumeName: "uploads", MountPath: "/app/storage/uploads"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("mounts = %+v, want %+v", got, want)
	}
}
