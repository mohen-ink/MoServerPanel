package native

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"time"
)

const Socket = "/run/mo-server-panel-control.sock"

type Request struct {
	Action  string
	Payload json.RawMessage
}

type response struct {
	Data  json.RawMessage
	Error string
}

type Handler func(context.Context, Request) (any, error)

func Command(ctx context.Context, path string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Env = []string{"LC_ALL=C", "PATH=/usr/sbin:/usr/bin:/sbin:/bin"}
	return cmd
}

func Serve(handle Handler) error {
	if os.Geteuid() != 0 {
		return errors.New("控制服务仅允许由 systemd 启动")
	}
	var req Request
	if err := json.NewDecoder(io.LimitReader(os.Stdin, 1<<20)).Decode(&req); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout(req.Action))
	defer cancel()
	value, err := handle(ctx, req)
	var reply response
	if err == nil {
		reply.Data, err = json.Marshal(value)
	}
	if err != nil {
		reply.Error = err.Error()
	}
	return json.NewEncoder(os.Stdout).Encode(reply)
}

func timeout(action string) time.Duration {
	if action == "upgrade" || action == "install-nginx" || action == "install-fail2ban" {
		return 12 * time.Minute
	}
	return 20 * time.Second
}

func Call(ctx context.Context, action string, input, result any, local Handler) error {
	payload, err := json.Marshal(input)
	if err != nil {
		return err
	}
	req := Request{Action: action, Payload: payload}
	ctx, cancel := context.WithTimeout(ctx, timeout(action)+3*time.Second)
	defer cancel()
	var reply response
	// Even UID 0 is sandboxed in the panel unit. Only an unrestricted local
	// invocation can run these operations without the control socket.
	if os.Geteuid() == 0 && local != nil && os.Getenv("MSP_USE_CONTROL_SOCKET") != "1" {
		value, err := local(ctx, req)
		if err != nil {
			return err
		}
		reply.Data, err = json.Marshal(value)
		if err != nil {
			return err
		}
	} else {
		conn, err := new(net.Dialer).DialContext(ctx, "unix", Socket)
		if err != nil {
			return errors.New("本机受限控制服务不可用，请检查 mo-server-panel-control.socket")
		}
		defer conn.Close()
		deadline, _ := ctx.Deadline()
		if err := conn.SetDeadline(deadline); err != nil {
			return err
		}
		if err := json.NewEncoder(conn).Encode(req); err != nil {
			return err
		}
		if err := json.NewDecoder(io.LimitReader(conn, 8<<20)).Decode(&reply); err != nil {
			return err
		}
		if reply.Error != "" {
			return errors.New(reply.Error)
		}
	}
	if result != nil {
		return json.Unmarshal(reply.Data, result)
	}
	return nil
}
