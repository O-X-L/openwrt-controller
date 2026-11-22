package settings

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-playground/validator/v10"

	"controller/internal/db"
	"controller/internal/types"
)

const testKey = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl admin@example"

func putSSH(t *testing.T, body string) (*httptest.ResponseRecorder, *types.DeviceSSHSettings) {
	t.Helper()
	var got *types.DeviceSSHSettings
	store := &db.DataStore{
		Group: &db.TestMockGroupStore{
			GetGroupByIDFunc: func(id int) (types.Group, error) { return types.Group{ID: id}, nil },
		},
		SSHSettings: &db.TestMockDeviceSSHSettingsStore{
			UpsertSSHSettingsFunc: func(groupID int, fields types.DeviceSSHSettings) (types.DeviceSSHSettings, error) {
				got = &fields
				fields.GroupID = groupID
				return fields, nil
			},
		},
	}
	req := httptest.NewRequest(http.MethodPut, "/api/groups/3/settings/device_ssh", strings.NewReader(body))
	req.SetPathValue("id", "3")
	rec := httptest.NewRecorder()
	HandleDeviceSSHPut(store, validator.New())(rec, req)
	return rec, got
}

func TestHandleDeviceSSHGetSynthesizesAllNilWhenNoOverridesExist(t *testing.T) {
	store := &db.DataStore{
		Group: &db.TestMockGroupStore{
			GetGroupByIDFunc: func(id int) (types.Group, error) { return types.Group{ID: id}, nil },
		},
		SSHSettings: &db.TestMockDeviceSSHSettingsStore{
			GetSSHSettingsByGroupFunc: func(int) (types.DeviceSSHSettings, error) {
				return types.DeviceSSHSettings{}, db.ErrNotFound
			},
		},
	}
	req := httptest.NewRequest(http.MethodGet, "/api/groups/3/settings/device_ssh", nil)
	req.SetPathValue("id", "3")
	rec := httptest.NewRecorder()
	HandleDeviceSSHGet(store)(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"authorized_keys":null`) || !strings.Contains(rec.Body.String(), `"port":null`) {
		t.Errorf("expected an all-nil synthesized object, got %s", rec.Body.String())
	}
}

func TestHandleDeviceSSHPutSuccess(t *testing.T) {
	body, _ := json.Marshal(map[string]any{"port": 2222, "password_auth": false, "authorized_keys": []string{testKey}})
	rec, got := putSSH(t, string(body))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if got == nil || got.Port == nil || *got.Port != 2222 || got.PasswordAuth == nil || *got.PasswordAuth ||
		len(got.AuthorizedKeys) != 1 || got.Enabled != nil {
		t.Errorf("unexpected upsert fields: %+v", got)
	}
}

func TestHandleDeviceSSHPutKeepsAnEmptyKeyListApartFromInherit(t *testing.T) {
	rec, got := putSSH(t, `{"authorized_keys": []}`)
	if rec.Code != http.StatusOK || got == nil || got.AuthorizedKeys == nil {
		t.Fatalf("an empty list must reach the store as non-nil (manage the file, no keys): %d %+v", rec.Code, got)
	}
	rec, got = putSSH(t, `{}`)
	if rec.Code != http.StatusOK || got == nil || got.AuthorizedKeys != nil {
		t.Fatalf("an omitted list must reach the store as nil (inherit): %d %+v", rec.Code, got)
	}
}

func TestHandleDeviceSSHPutValidation(t *testing.T) {
	cases := map[string]string{
		"port 0":              `{"port": 0}`,
		"port too high":       `{"port": 65536}`,
		"not a key":           `{"authorized_keys": ["hello"]}`,
		"private key":         `{"authorized_keys": ["-----BEGIN OPENSSH PRIVATE KEY-----"]}`,
		"line break in a key": `{"authorized_keys": ["ssh-ed25519 AAAA a\nssh-rsa AAAA b"]}`,
		"key options":         `{"authorized_keys": ["command=\"/bin/sh\" ssh-ed25519 AAAA a"]}`,
		"dss key":             `{"authorized_keys": ["ssh-dss AAAA a"]}`,
	}
	for name, body := range cases {
		if rec, got := putSSH(t, body); rec.Code != http.StatusBadRequest || got != nil {
			t.Errorf("%s: expected 400 without an upsert, got %d", name, rec.Code)
		}
	}

	var many []string
	for range maxAuthorizedKeys + 1 {
		many = append(many, testKey)
	}
	body, _ := json.Marshal(map[string]any{"authorized_keys": many})
	if rec, _ := putSSH(t, string(body)); rec.Code != http.StatusBadRequest {
		t.Errorf("too many keys: expected 400, got %d", rec.Code)
	}
}

func TestHandleDeviceSSHPutAcceptsTheCommonKeyTypes(t *testing.T) {
	for _, k := range []string{
		testKey,
		"ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAABAQ== user@host",
		"ecdsa-sha2-nistp256 AAAAE2VjZHNhLXNoYTItbmlzdHAyNTY=",
		"sk-ssh-ed25519@openssh.com AAAAGnNrLXNzaC1lZDI1NTE5QG9wZW5zc2guY29t yubikey",
	} {
		body, _ := json.Marshal(map[string]any{"authorized_keys": []string{k}})
		if rec, _ := putSSH(t, string(body)); rec.Code != http.StatusOK {
			t.Errorf("%q: expected 200, got %d: %s", k, rec.Code, rec.Body.String())
		}
	}
}

func TestHandleDeviceSSHPutUnknownGroupReturns404(t *testing.T) {
	store := &db.DataStore{
		Group: &db.TestMockGroupStore{
			GetGroupByIDFunc: func(int) (types.Group, error) { return types.Group{}, db.ErrNotFound },
		},
		SSHSettings: &db.TestMockDeviceSSHSettingsStore{},
	}
	req := httptest.NewRequest(http.MethodPut, "/api/groups/9/settings/device_ssh", bytes.NewReader([]byte(`{}`)))
	req.SetPathValue("id", "9")
	rec := httptest.NewRecorder()
	HandleDeviceSSHPut(store, validator.New())(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
}

func TestHandleDeviceSSHDeleteSuccess(t *testing.T) {
	deleted := 0
	store := &db.DataStore{
		Group: &db.TestMockGroupStore{
			GetGroupByIDFunc: func(id int) (types.Group, error) { return types.Group{ID: id}, nil },
		},
		SSHSettings: &db.TestMockDeviceSSHSettingsStore{
			DeleteSSHSettingsFunc: func(groupID int) error { deleted = groupID; return nil },
		},
	}
	req := httptest.NewRequest(http.MethodDelete, "/api/groups/3/settings/device_ssh", nil)
	req.SetPathValue("id", "3")
	rec := httptest.NewRecorder()
	HandleDeviceSSHDelete(store)(rec, req)
	if rec.Code != http.StatusOK || deleted != 3 {
		t.Fatalf("expected 200 and the group's row deleted, got %d (deleted %d)", rec.Code, deleted)
	}
}
