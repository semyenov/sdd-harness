package api

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type OwnershipListOutput struct {
	Body struct {
		Owners []store.URIOwnership `json:"owners"`
	}
}

type OwnershipConflictsInput struct {
	VikingURI string `query:"viking_uri"`
	Limit     int    `query:"limit"`
}

type OwnershipConflictsOutput struct {
	Body struct {
		Conflicts []store.URIOwnershipConflict `json:"conflicts"`
	}
}

type OwnershipTransferInput struct {
	Body struct {
		VikingURI      string `json:"viking_uri" minLength:"1"`
		NewSourceID    string `json:"new_source_id" minLength:"1"`
		NewExternalKey string `json:"new_external_key" minLength:"1"`
		NewMaterialID  string `json:"new_material_id" minLength:"1"`
		TransitionKey  string `json:"transition_key,omitempty"`
	}
}

type OwnershipTransferOutput struct {
	Body struct {
		Ownership *store.URIOwnership      `json:"ownership"`
		Intent    *store.PublicationIntent `json:"intent"`
	}
}

func registerOwnershipRoutes(api huma.API, deps Dependencies) {
	rel, ok := deps.Repo.(store.ReliabilityRepository)
	if !ok {
		return
	}

	huma.Register(api, huma.Operation{
		OperationID: "list-uri-ownership",
		Method:      http.MethodGet,
		Path:        "/api/v1/context/ownership",
		Summary:     "List canonical URI ownership and sanitized publication status",
	}, func(ctx context.Context, _ *struct{}) (*OwnershipListOutput, error) {
		owners, err := rel.ListURIOwnership(ctx)
		if err != nil {
			return nil, huma.Error500InternalServerError("list uri ownership failed")
		}
		out := &OwnershipListOutput{}
		out.Body.Owners = owners
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "list-uri-ownership-conflicts",
		Method:      http.MethodGet,
		Path:        "/api/v1/context/ownership/conflicts",
		Summary:     "List sanitized canonical URI ownership conflicts",
	}, func(ctx context.Context, in *OwnershipConflictsInput) (*OwnershipConflictsOutput, error) {
		conflicts, err := rel.ListURIOwnershipConflicts(ctx, strings.TrimSpace(in.VikingURI), in.Limit)
		if err != nil {
			return nil, huma.Error500InternalServerError("list uri ownership conflicts failed")
		}
		out := &OwnershipConflictsOutput{}
		out.Body.Conflicts = conflicts
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "transfer-uri-ownership",
		Method:      http.MethodPost,
		Path:        "/api/v1/context/ownership/transfer",
		Summary:     "Explicitly transfer canonical URI ownership and queue reconciliation (admin)",
	}, func(ctx context.Context, in *OwnershipTransferInput) (*OwnershipTransferOutput, error) {
		actor := ActorFromContext(ctx)
		if actor == nil || actor.Role != contracts.RoleAdmin {
			return nil, huma.Error403Forbidden("admin role required for ownership transfer")
		}
		own, intent, err := rel.TransferURIOwnership(ctx, store.OwnershipTransferInput{
			VikingURI:      strings.TrimSpace(in.Body.VikingURI),
			NewSourceID:    strings.TrimSpace(in.Body.NewSourceID),
			NewExternalKey: strings.TrimSpace(in.Body.NewExternalKey),
			NewMaterialID:  strings.TrimSpace(in.Body.NewMaterialID),
			TransitionKey:  strings.TrimSpace(in.Body.TransitionKey),
			ActorID:        actor.ID,
		})
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return nil, huma.Error404NotFound("target material not found")
			}
			return nil, huma.Error500InternalServerError("ownership transfer failed")
		}
		out := &OwnershipTransferOutput{}
		out.Body.Ownership = own
		out.Body.Intent = intent
		return out, nil
	})
}
