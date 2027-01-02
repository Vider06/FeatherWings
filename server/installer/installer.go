package installer

import (
	"context"
	"emperror.dev/errors"
	"github.com/asaskevich/govalidator"

	"github.com/mythicalltd/featherwings/remote"
	"github.com/mythicalltd/featherwings/server"
)

type Installer struct {
	server            *server.Server
	StartOnCompletion bool
}

type ServerDetails struct {
	UUID              string `json:"uuid"`
	StartOnCompletion bool   `json:"start_on_completion"`
}

// New validates the received data to ensure that all the required fields
// have been passed along in the request. This should be manually run before
// calling Execute().
func FetchConfiguration(ctx context.Context, manager *server.Manager, details ServerDetails) (remote.ServerConfigurationResponse, error) {
	if !govalidator.IsUUIDv4(details.UUID) {
		return remote.ServerConfigurationResponse{}, NewValidationError("uuid provided was not in a valid format")
	}
	configuration, err := manager.Client().GetServerConfiguration(ctx, details.UUID)
	if err != nil {
		if !remote.IsRequestError(err) { return remote.ServerConfigurationResponse{}, errors.WithStackIf(err) }
		return remote.ServerConfigurationResponse{}, errors.WrapIf(err, "installer: could not get server configuration from remote API")
	}
	return configuration, nil
}

// NewFromConfiguration performs only local initialization. Call FetchConfiguration
// before acquiring host-wide allocation or topology locks.
func NewFromConfiguration(manager *server.Manager, details ServerDetails, configuration remote.ServerConfigurationResponse) (*Installer, error) {
	if !govalidator.IsUUIDv4(details.UUID) {
		return nil, NewValidationError("uuid provided was not in a valid format")
	}
	instance, err := manager.InitServer(details.UUID, configuration)
	if err != nil { return nil, errors.WrapIf(err, "installer: could not init server instance") }
	return &Installer{server: instance, StartOnCompletion: details.StartOnCompletion}, nil
}

func New(ctx context.Context, manager *server.Manager, details ServerDetails) (*Installer, error) {
	configuration, err := FetchConfiguration(ctx, manager, details)
	if err != nil { return nil, err }
	return NewFromConfiguration(manager, details, configuration)
}

// Server returns the server instance.
func (i *Installer) Server() *server.Server {
	return i.server
}
