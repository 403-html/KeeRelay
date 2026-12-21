// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"text/tabwriter"
	"time"

	"github.com/403-html/keerelay/adapter/httpapi"
	"github.com/403-html/keerelay/app/relay"
	"github.com/403-html/keerelay/core/vault"
)

// The control socket is in its own directory of the data directory. Only
// the user of the server can open it, so it needs no token.
const (
	controlDir    = "control"
	controlSocket = "code.sock"
	controlMode   = 0o700
	controlHost   = "http://keerelay"
	timeLayout    = "2006-01-02 15:04"
	tablePadding  = 2
)

// controlCommands are the commands of the owner, with their number of
// arguments.
var controlCommands = map[string]int{"code": 0, "devices": 0, "revoke": 1}

func socketPath(dataDir string) string { return filepath.Join(dataDir, controlDir, controlSocket) }

// owner is what the owner of the server controls. A revoke also closes
// the event streams of the device.
type owner struct {
	*relay.Service
	hub *httpapi.Hub
}

func (owner owner) Revoke(id string) error {
	if err := owner.Service.Revoke(id); err != nil {
		return err
	}
	owner.hub.Drop(id)
	return nil
}

// controlled is the port of the control socket.
type controlled interface {
	NewCode() (vault.Code, error)
	Devices() []vault.Device
	Revoke(id string) error
}

// deviceRow is a device on the control socket, without its token digest.
type deviceRow struct {
	DeviceID string     `json:"id"`
	Name     string     `json:"name"`
	Created  time.Time  `json:"created"`
	Revoked  *time.Time `json:"revoked,omitempty"`
}

// listenControl serves the commands of the owner on the control socket.
func listenControl(dataDir string, server controlled, logger *slog.Logger) (io.Closer, error) {
	dir := filepath.Join(dataDir, controlDir)
	if err := os.MkdirAll(dir, controlMode); err != nil {
		return nil, err
	}
	if err := os.Chmod(dir, controlMode); err != nil {
		return nil, err
	}
	// The lock of the data directory makes sure that an old socket is not
	// in use.
	if err := os.Remove(socketPath(dataDir)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	listener, err := net.Listen("unix", socketPath(dataDir))
	if err != nil {
		return nil, err
	}
	httpServer := &http.Server{Handler: controlRoutes(server, logger), ReadHeaderTimeout: readHeaderTimeout}
	go func() { _ = httpServer.Serve(listener) }()
	return httpServer, nil
}

func controlRoutes(server controlled, logger *slog.Logger) http.Handler {
	answer := func(writer http.ResponseWriter, status int, body any, err error) {
		switch {
		case errors.Is(err, vault.ErrNotFound):
			status, body = http.StatusNotFound, map[string]string{"error": "there is no device with this ID"}
		case err != nil:
			logger.Error("control failed", slog.String("error", err.Error()))
			status, body = http.StatusInternalServerError, map[string]string{"error": "internal server error"}
		}
		writer.Header().Set("Content-Type", "application/json")
		writer.WriteHeader(status)
		_ = json.NewEncoder(writer).Encode(body)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /code", func(writer http.ResponseWriter, _ *http.Request) {
		code, err := server.NewCode()
		answer(writer, http.StatusCreated, code, err)
	})
	mux.HandleFunc("GET /devices", func(writer http.ResponseWriter, _ *http.Request) {
		var rows []deviceRow
		for _, device := range server.Devices() {
			rows = append(rows, deviceRow{device.DeviceID, device.Name, device.Created, device.Revoked})
		}
		answer(writer, http.StatusOK, rows, nil)
	})
	mux.HandleFunc("DELETE /devices/{id}", func(writer http.ResponseWriter, request *http.Request) {
		answer(writer, http.StatusOK, map[string]string{}, server.Revoke(request.PathValue("id")))
	})
	return mux
}

// control runs a command of the owner on the control socket.
func control(name string, args []string, out io.Writer, getenv func(string) string) int {
	flags := flag.NewFlagSet("keerelay-server "+name, flag.ContinueOnError)
	path := flags.String("config", getenv("KEERELAY_CONFIG"), "YAML configuration file")
	if err := flags.Parse(args); err != nil {
		return exitError
	}
	err := fmt.Errorf("%s needs %d arguments", name, controlCommands[name])
	if flags.NArg() == controlCommands[name] {
		err = runControl(name, *path, flags.Args(), out)
	}
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "%s: %v\n", name, err)
		return exitError
	}
	return exitOK
}

func runControl(name, path string, args []string, out io.Writer) error {
	conf, err := loadConfig(path)
	if err != nil {
		return err
	}
	socket := socketPath(conf.DataDir)
	client := &http.Client{Timeout: readHeaderTimeout, Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var dialer net.Dialer
			return dialer.DialContext(ctx, "unix", socket)
		},
	}}
	switch name {
	case "code":
		var code vault.Code
		if err = controlCall(client, http.MethodPost, "/code", &code); err == nil {
			_, _ = fmt.Fprintf(out, "Code: %s\nIt adds one device. It works until %s.\n",
				code.Text, code.Expires.Format(timeLayout+" MST"))
		}
	case "devices":
		var rows []deviceRow
		if err = controlCall(client, http.MethodGet, "/devices", &rows); err == nil {
			printDevices(out, rows)
		}
	default:
		if err = controlCall(client, http.MethodDelete, "/devices/"+args[0], &struct{}{}); err == nil {
			_, _ = fmt.Fprintf(out, "Device %s is revoked. Its token does not work now.\n", args[0])
		}
	}
	return err
}

func controlCall(client *http.Client, method, route string, body any) error {
	request, err := http.NewRequest(method, controlHost+route, http.NoBody)
	if err != nil {
		return err
	}
	response, err := client.Do(request)
	if err != nil {
		return fmt.Errorf("is the server running? %w", err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode >= http.StatusBadRequest {
		var message struct {
			Error string `json:"error"`
		}
		_ = json.NewDecoder(response.Body).Decode(&message)
		return fmt.Errorf("the server refused: %q", message.Error)
	}
	return json.NewDecoder(response.Body).Decode(body)
}

func printDevices(out io.Writer, rows []deviceRow) {
	table := tabwriter.NewWriter(out, 0, 0, tablePadding, ' ', 0)
	_, _ = fmt.Fprintln(table, "ID\tNAME\tADDED\tREVOKED")
	for _, row := range rows {
		revoked := "-"
		if row.Revoked != nil {
			revoked = row.Revoked.Format(timeLayout)
		}
		_, _ = fmt.Fprintf(table, "%s\t%q\t%s\t%s\n", row.DeviceID, row.Name, row.Created.Format(timeLayout), revoked)
	}
	_ = table.Flush()
}
