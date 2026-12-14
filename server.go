package varlink

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
)

// ServerRequest is a request coming from a Varlink client.
type ServerRequest struct {
	Method     string          `json:"method"`
	Parameters json.RawMessage `json:"parameters"`
	Oneway     bool            `json:"oneway,omitempty"`
	More       bool            `json:"more,omitempty"`
	Upgrade    bool            `json:"upgrade,omitempty"`
}

// UnmarshalJSON sanitizes a client input.
func (req *ServerRequest) UnmarshalJSON(data []byte) error {
	// a temporary type alias helps us unmarshall the struct
	// without recursing into this method by accident
	type rawServerRequest ServerRequest
	if err := json.Unmarshal(data, (*rawServerRequest)(req)); err != nil {
		return err
	}

	// 'parameters' field may be missing (issue #20)
	if len(req.Parameters) == 0 {
		req.Parameters = json.RawMessage("{}")
	}
	return nil
}

type serverReply struct {
	Parameters interface{} `json:"parameters"`
	Continues  bool        `json:"continues,omitempty"`
	Error      string      `json:"error,omitempty"`
}

// ServerError is an error to be sent to a Varlink client.
type ServerError struct {
	Name       string
	Parameters interface{}
}

// Error implements the error interface.
func (err *ServerError) Error() string {
	return fmt.Sprintf("varlink: server call failed: %v", err.Name)
}

// ServerCall represents an in-progress Varlink method call.
//
// Handlers may call Reply any number of times, then they must end the call
// with CloseWithReply.
type ServerCall struct {
	conn *conn
	req  *ServerRequest
	done bool
}

func (call *ServerCall) reply(reply *serverReply) error {
	if reply.Continues {
		if !call.req.More {
			return fmt.Errorf("varlink: ServerCall.Reply called for a request without More set")
		}
	} else {
		if call.done {
			return fmt.Errorf("varlink: ServerCall.CloseWithReply called twice")
		}
		call.done = true
	}
	if call.req.Oneway {
		return nil
	}
	return call.conn.writeMessage(reply)
}

// Reply sends a non-final reply.
//
// This can only be used if ServerRequest.More is set to true.
func (call *ServerCall) Reply(parameters interface{}) error {
	return call.reply(&serverReply{
		Parameters: parameters,
		Continues:  true,
	})
}

// CloseWithReply sends a final reply and closes the call.
//
// No more replies may be sent.
func (call *ServerCall) CloseWithReply(parameters interface{}) error {
	return call.reply(&serverReply{Parameters: parameters})
}

// IsUpgrade returns true if the client requested the connection to be upgraded.
func (call *ServerCall) IsUpgrade() bool {
	return call.req.Upgrade
}

// NetConn returns the underlying connection.
//
// Reading from or writing to this connection will corrupt the Varlink
// connection.
func (call *ServerCall) NetConn() net.Conn {
	return call.conn.Conn
}

// HijackWithReply sends a final reply, then takes over the connection, giving
// up Varlink message framing.
//
// This can only be used for a request with Upgrade set. The connection is then
// used through the returned io.ReadWriteCloser.
// The caller is responsible for closing the connection once done.
func (call *ServerCall) HijackWithReply(parameters interface{}) (io.ReadWriteCloser, error) {
	if !call.req.Upgrade {
		return nil, fmt.Errorf("varlink: ServerCall.HijackWithReply called for a request without Upgrade set")
	}
	if call.req.Oneway {
		return nil, fmt.Errorf("varlink: ServerCall.HijackWithReply called for a oneway request")
	}
	if err := call.reply(&serverReply{Parameters: parameters}); err != nil {
		return nil, err
	}
	return call.conn.hijack()
}

// A Handler processes Varlink requests.
type Handler interface {
	HandleVarlink(call *ServerCall, req *ServerRequest) error
}

// Server is a Varlink server.
//
// The Handler field must be set to a Varlink request handler.
type Server struct {
	Handler Handler
}

// NewServer creates a new Varlink server.
func NewServer() *Server {
	return &Server{}
}

// Serve listens for connections.
func (srv *Server) Serve(ln net.Listener) error {
	for {
		conn, err := ln.Accept()
		if err != nil {
			return err
		}
		go func() {
			if err := srv.serveConn(newConn(conn)); err != nil {
				log.Printf("varlink: serving connection: %v", err)
			}
		}()
	}
}

func (srv *Server) serveConn(conn *conn) error {
	defer conn.Close()

	for {
		var req ServerRequest
		if err := conn.readMessage(&req); err == io.EOF {
			return nil
		} else if err != nil {
			return fmt.Errorf("reading request: %v", err)
		}

		call := &ServerCall{
			conn: conn,
			req:  &req,
		}
		err := srv.Handler.HandleVarlink(call, &req)
		if conn.hijacked.Load() {
			return err
		}
		var verr *ServerError
		if errors.As(err, &verr) {
			if req.Oneway {
				continue
			}
			if err := call.reply(&serverReply{
				Error:      verr.Name,
				Parameters: verr.Parameters,
			}); err != nil {
				return fmt.Errorf("writing error: %v", err)
			}
		} else if err != nil {
			return fmt.Errorf("handling call: %v", err)
		}

		if !req.Oneway && !call.done {
			return fmt.Errorf("varlink: ServerCall.CloseWithReply not called")
		}

		if req.Upgrade && err == nil {
			return fmt.Errorf("varlink: handler did not hijack an upgrade request for %q", req.Method)
		}
	}
}
