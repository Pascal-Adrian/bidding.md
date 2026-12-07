package catalog

import (
	"log/slog"
	"net/http"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/httpx"
)

// Handler serves the catalog endpoints. Routes are registered in cmd/api/routes.go.
type Handler struct {
	svc    *Service
	logger *slog.Logger
}

// NewHandler returns the catalog handler.
func NewHandler(svc *Service, logger *slog.Logger) *Handler {
	return &Handler{svc: svc, logger: logger}
}

// categoryResponse is one node of GET /api/categories. Children is always an array ([] for a
// leaf), so the frontend never has to check for null.
type categoryResponse struct {
	ID       int32              `json:"id"`
	Slug     string             `json:"slug"`
	Name     string             `json:"name"`
	Children []categoryResponse `json:"children"`
}

// toCategoryResponse renders any node through the Category interface: it never asks whether
// the node is a Leaf or a Group.
func toCategoryResponse(c Category) categoryResponse {
	children := c.Children()
	resp := categoryResponse{ID: c.ID(), Slug: c.Slug(), Name: c.Name(), Children: make([]categoryResponse, len(children))}
	for i, child := range children {
		resp.Children[i] = toCategoryResponse(child)
	}
	return resp
}

// categoriesResponse is the body of GET /api/categories: the top-level categories.
type categoriesResponse struct {
	Categories []categoryResponse `json:"categories"`
}

// Categories handles GET /api/categories: 200 + the category tree. Public, no login needed.
func (h *Handler) Categories(w http.ResponseWriter, r *http.Request) {
	root, err := h.svc.Categories(r.Context())
	if err != nil {
		h.logger.ErrorContext(r.Context(), "catalog handler", "err", err)
		httpx.WriteError(w, http.StatusInternalServerError, httpx.Error{Code: "internal", Message: "something went wrong"})
		return
	}
	// The root itself is unnamed; the client gets its children.
	httpx.WriteJSON(w, http.StatusOK, categoriesResponse{Categories: toCategoryResponse(root).Children})
}
