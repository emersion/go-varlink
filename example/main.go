package main

import (
	"log"
	"net"
	"os"

	"github.com/emersion/go-varlink"
	"github.com/emersion/go-varlink/example/internal/varlink/calcapi"
	"github.com/emersion/go-varlink/example/internal/varlink/stringapi"
)

type calcBackend struct{}

func (calcBackend) Multiply(call calcapi.MultiplyCall, in *calcapi.MultiplyIn) error {
	return call.CloseWithReply(&calcapi.MultiplyOut{Result: in.A * in.B})
}

func (calcBackend) Divide(call calcapi.DivideCall, in *calcapi.DivideIn) error {
	if in.B == 0 {
		return &calcapi.DivisionByZeroError{}
	}
	return call.CloseWithReply(&calcapi.DivideOut{Result: in.A / in.B})
}

type stringBackend struct{}

func (stringBackend) Repeat(call stringapi.RepeatCall, in *stringapi.RepeatIn) error {
	return call.CloseWithReply(&stringapi.RepeatOut{Output: in.Input})
}

func (stringBackend) Reverse(call stringapi.ReverseCall, in *stringapi.ReverseIn) error {
	result := make([]rune, len(in.Input))
	for i, char := range in.Input {
		result[len(in.Input)-i-1] = char
	}
	return call.CloseWithReply(&stringapi.ReverseOut{Output: string(result)})
}

func (stringBackend) Random(call stringapi.RandomCall, _ *stringapi.RandomIn) error {
	// chosen by a fair dice roll, guaranteed to be random.
	return call.CloseWithReply(&stringapi.RandomOut{Output: "4"})
}

func main() {
	registry := varlink.NewRegistry(&varlink.RegistryOptions{
		Vendor:  "emersion/go-varlink",
		Product: "usage example",
		Version: "1.0",
		URL:     "https://github.com/emersion/go-varlink",
	})

	calcapi.Handler{Backend: calcBackend{}}.Register(registry)
	stringapi.Handler{Backend: stringBackend{}}.Register(registry)

	_ = os.Remove("./org.example.sock")
	listener, err := net.Listen("unix", "./org.example.sock")
	if err != nil {
		log.Fatal(err.Error())
	}
	defer listener.Close()

	server := varlink.NewServer()
	server.Handler = registry
	if err = server.Serve(listener); err != nil {
		log.Fatal(err.Error())
	}
}
