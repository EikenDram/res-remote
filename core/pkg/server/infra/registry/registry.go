package registry

import (
	"encoding/json"
	"os"

	"github.com/EikenDram/res-remote/core/pkg/server/model"
)

func Load(path string) (*model.Registry, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return &model.Registry{}, nil
	}
	if err != nil {
		return nil, err
	}
	var r model.Registry
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

func Save(path string, r *model.Registry) error {
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func WorkspaceByID(r *model.Registry, id string) *model.Workspace {
	for i := range r.Workspaces {
		if r.Workspaces[i].ID == id {
			return &r.Workspaces[i]
		}
	}
	return nil
}

func ActiveSession(r *model.Registry, workspaceID string) *model.Session {
	for i := range r.Sessions {
		s := &r.Sessions[i]
		if s.WorkspaceID == workspaceID && s.Status == "active" {
			return s
		}
	}
	return nil
}

func SessionByID(r *model.Registry, id string) *model.Session {
	for i := range r.Sessions {
		if r.Sessions[i].ID == id {
			return &r.Sessions[i]
		}
	}
	return nil
}

func DeviceBySerial(r *model.Registry, serial string) *model.Device {
	for i := range r.Devices {
		if r.Devices[i].CertSerial == serial {
			return &r.Devices[i]
		}
	}
	return nil
}
