// Package pluginv1 is version 1 of the protocol between Checky and a plugin: the generated messages, how a process is
// recognised, and the checks both sides apply. The author of a plugin uses package sdk instead.
package pluginv1

import (
	"context"

	"github.com/hashicorp/go-plugin"
	"google.golang.org/grpc"
)

//go:generate protoc --proto_path=. --go_out=. --go_opt=paths=source_relative --go-grpc_out=. --go-grpc_opt=paths=source_relative plugin.proto

// ProtocolVersion is what go-plugin compares at the start of a process.
const ProtocolVersion = 1

// MaxReport is the size in bytes of the largest message Checky takes from a plugin.
const MaxReport = 64 << 20

// Handshake tells a program that Checky started it. The cookie is no secret: it only gives somebody who starts a plugin
// by hand a readable message.
var Handshake = plugin.HandshakeConfig{
	ProtocolVersion: ProtocolVersion, MagicCookieKey: "CHECKY_PLUGIN", MagicCookieValue: "checky-plugin-v1",
}

const service = "checky"

// Connection is a running plugin as Checky sees it.
type Connection struct {
	PluginClient

	Broker *plugin.GRPCBroker
}

// ClientSet is what Checky expects of the program.
func ClientSet() plugin.PluginSet { return plugin.PluginSet{service: &transport{}} }

// ServerSet is what a program serves. newServer gets the broker on which the host answers.
func ServerSet(newServer func(*plugin.GRPCBroker) PluginServer) plugin.PluginSet {
	return plugin.PluginSet{service: &transport{newServer: newServer}}
}

// Connect returns the plugin behind a client. It starts the process when it does not run yet.
func Connect(client *plugin.Client) (*Connection, error) {
	protocol, err := client.Client()
	if err != nil {
		return nil, err
	}
	raw, err := protocol.Dispense(service)
	if err != nil {
		return nil, err
	}
	return raw.(*Connection), nil //nolint:errcheck // GRPCClient below returns nothing else
}

type transport struct {
	plugin.NetRPCUnsupportedPlugin

	newServer func(*plugin.GRPCBroker) PluginServer
}

// GRPCServer is called in the program of the plugin.
func (t *transport) GRPCServer(broker *plugin.GRPCBroker, server *grpc.Server) error {
	RegisterPluginServer(server, t.newServer(broker))
	return nil
}

// GRPCClient is called in Checky.
func (t *transport) GRPCClient(_ context.Context, broker *plugin.GRPCBroker, conn *grpc.ClientConn) (any, error) {
	return &Connection{PluginClient: NewPluginClient(conn), Broker: broker}, nil
}
