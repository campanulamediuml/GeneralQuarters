package bot

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
	"sync/atomic"
)

type rpcRequest struct {
	ID     string `json:"id"`
	Method string `json:"method"`
	Params any    `json:"params,omitempty"`
}

type rpcResponse struct {
	ID     string          `json:"id"`
	OK     bool            `json:"ok"`
	Result json.RawMessage `json:"result"`
	Error  *RPCError       `json:"error"`
}

type RPCError struct {
	Message string `json:"message"`
	Kind    string `json:"kind"`
	Status  int    `json:"status"`
}

func (e *RPCError) Error() string { return e.Message }

type cliClient struct {
	stdin   io.WriteCloser
	cmd     *exec.Cmd
	mu      sync.Mutex
	nextID  atomic.Uint64
	pending map[string]chan rpcResponse
	done    chan struct{}
	err     error
}

func startCLI(ctx context.Context, path, server, stateDir string) (*cliClient, error) {
	cmd := exec.CommandContext(ctx, path, "-server", server, "-state-dir", stateDir)
	cmd.Stderr = os.Stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("启动gqcli：%w", err)
	}
	client := &cliClient{stdin: stdin, cmd: cmd, pending: map[string]chan rpcResponse{}, done: make(chan struct{})}
	go client.readResponses(stdout)
	go func() {
		err := cmd.Wait()
		client.mu.Lock()
		client.err = err
		client.mu.Unlock()
		close(client.done)
	}()
	return client, nil
}

func (c *cliClient) readResponses(stdout io.Reader) {
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 64*1024), 2<<20)
	for scanner.Scan() {
		var response rpcResponse
		if json.Unmarshal(scanner.Bytes(), &response) != nil {
			continue
		}
		c.mu.Lock()
		channel := c.pending[response.ID]
		delete(c.pending, response.ID)
		c.mu.Unlock()
		if channel != nil {
			channel <- response
		}
	}
}

func (c *cliClient) call(ctx context.Context, method string, params any, target any) error {
	return c.callID(ctx, fmt.Sprintf("bot-%d", c.nextID.Add(1)), method, params, target)
}

func (c *cliClient) callID(ctx context.Context, id, method string, params any, target any) error {
	c.mu.Lock()
	if c.err != nil {
		err := c.err
		c.mu.Unlock()
		return fmt.Errorf("gqcli已退出：%w", err)
	}
	channel := make(chan rpcResponse, 1)
	c.pending[id] = channel
	data, err := json.Marshal(rpcRequest{ID: id, Method: method, Params: params})
	if err == nil {
		_, err = c.stdin.Write(append(data, '\n'))
	}
	c.mu.Unlock()
	if err != nil {
		return err
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-c.done:
		return fmt.Errorf("gqcli连接已退出")
	case response := <-channel:
		if !response.OK {
			if response.Error != nil {
				return response.Error
			}
			return fmt.Errorf("%s失败", method)
		}
		if target != nil && len(response.Result) > 0 {
			return json.Unmarshal(response.Result, target)
		}
		return nil
	}
}

func (c *cliClient) close() {
	c.mu.Lock()
	_ = c.stdin.Close()
	c.mu.Unlock()
}
