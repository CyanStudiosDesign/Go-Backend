// Package handlers implements HTTP access control and handlers over internal/db.
package handlers

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/CyanStudiosDesign/Go-Backend/internal/auth"
	"github.com/CyanStudiosDesign/Go-Backend/internal/collectionauth"
	"github.com/CyanStudiosDesign/Go-Backend/internal/db"
	"github.com/CyanStudiosDesign/Go-Backend/internal/httpx"
	"github.com/CyanStudiosDesign/Go-Backend/internal/permissions"
	"github.com/CyanStudiosDesign/Go-Backend/internal/projectauth"
)

type access struct {
	Admin         bool
	Authenticated bool
	Rule          string
	OwnerColumn   string
	Policies      []db.Policy
	Operation     string
	OwnerValue    any
}

type accessContextKey int

const currentAccessKey accessContextKey = 0

func accessFromContext(ctx context.Context) access {
	value, _ := ctx.Value(currentAccessKey).(access)
	return value
}

// CollectionAccess gives valid admins unrestricted access, then evaluates
// collection rules for requests without a valid admin session.
func CollectionAccess(adminAuth *auth.Service, userAuth *projectauth.Service, next http.Handler) http.Handler {
	return collectionAccess(adminAuth, userAuth, "", next)
}

func collectionAccess(adminAuth *auth.Service, userAuth *projectauth.Service, operationOverride string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if cookie, err := r.Cookie(auth.CookieName); err == nil {
			if administrator, err := adminAuth.Validate(r.Context(), cookie.Value); err == nil {
				operation := operationOverride
				if operation == "" {
					operation = requestOperation(r.Method)
				}
				ctx := context.WithValue(r.Context(), currentAccessKey, access{Admin: true, Operation: operation})
				ctx = db.WithScope(ctx, db.Scope{Admin: true, Actor: fmt.Sprintf("admin:%v", administrator.ID)})
				next.ServeHTTP(w, r.WithContext(ctx))
				return
			} else if !errors.Is(err, auth.ErrUnauthorized) {
				handleError(w, err)
				return
			}
		}

		collection := r.PathValue("collection")
		operation := operationOverride
		if operation == "" {
			operation = requestOperation(r.Method)
		}
		matrix, matrixErr := db.Policies(collection)
		if matrixErr != nil {
			handleError(w, matrixErr)
			return
		}
		if len(matrix) > 0 {
			a := access{Rule: "policy", Policies: matrix, Operation: operation}
			if user, err := userAuth.Validate(r.Context(), projectauth.BearerToken(r)); err == nil {
				a.Authenticated = true
				a.OwnerValue = user.ID
			}
			actor := "anonymous"
			userID := ""
			if a.Authenticated {
				userID = fmt.Sprint(a.OwnerValue)
				actor = "user:" + userID
			}
			ctx := context.WithValue(r.Context(), currentAccessKey, a)
			ctx = db.WithScope(ctx, db.Scope{User: userID, Policies: matrix, Actor: actor})
			next.ServeHTTP(w, r.WithContext(ctx))
			return
		}

		hasRules, err := permissions.HasAnyRules(collection)
		if err != nil {
			handleError(w, err)
			return
		}
		if !hasRules {
			httpx.WriteError(w, http.StatusUnauthorized, "admin authentication required")
			return
		}

		operation = requestOperation(r.Method)
		if operationOverride != "" {
			operation = operationOverride
		}
		rule, ownerColumn, err := permissions.GetRule(collection, operation)
		if errors.Is(err, db.ErrNotFound) {
			rule = permissions.RuleAdmin
			err = nil
		}
		if err != nil {
			handleError(w, err)
			return
		}

		granted := access{Rule: rule, OwnerColumn: ownerColumn, Operation: operation}
		if rule == permissions.RuleAdmin {
			httpx.WriteError(w, http.StatusUnauthorized, "admin authentication required")
			return
		}
		if rule == permissions.RulePublic {
			if user, err := userAuth.Validate(r.Context(), projectauth.BearerToken(r)); err == nil {
				granted.OwnerValue = user.ID
				granted.Authenticated = true
			}
		}
		if rule != permissions.RulePublic {
			granted.Authenticated = true
			if user, err := userAuth.Validate(r.Context(), projectauth.BearerToken(r)); err == nil {
				granted.OwnerValue = user.ID
			} else {
				// Keep previously issued collection-scoped tokens working while
				// project-wide authentication becomes the canonical identity source.
				identity, legacyErr := collectionauth.Validate(collectionauth.BearerToken(r))
				if legacyErr != nil {
					httpx.WriteError(w, http.StatusUnauthorized, "user authentication required")
					return
				}
				if !identityMatchesRule(collection, ownerColumn, rule, identity) {
					httpx.WriteError(w, http.StatusUnauthorized, "token is not valid for this collection")
					return
				}
				granted.OwnerValue = identity.RowID
			}
		}

		ctx := context.WithValue(r.Context(), currentAccessKey, granted)
		actor := "anonymous"
		if granted.Authenticated {
			actor = "user:" + fmt.Sprint(granted.OwnerValue)
		}
		ctx = db.WithScope(ctx, db.Scope{Actor: actor})
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func requestOperation(method string) string {
	switch method {
	case http.MethodPost:
		return "create"
	case http.MethodGet, http.MethodHead:
		return "read"
	case http.MethodPatch, http.MethodPut:
		return "update"
	case http.MethodDelete:
		return "delete"
	default:
		return ""
	}
}

func identityMatchesRule(collection, ownerColumn, rule string, identity *collectionauth.Identity) bool {
	if rule == permissions.RuleAuthenticated {
		return identity.TableName == collection
	}

	if rule != permissions.RuleOwner {
		return true
	}

	target, err := db.ForeignKeyTarget(collection, ownerColumn)
	if err == nil {
		return identity.TableName == target
	}
	if !errors.Is(err, db.ErrNotFound) {
		return false
	}

	// If no foreign key expresses the owner collection, auth collections
	// still require their own token. Plain data tables accept the authenticated
	// identity and compare its row id to owner_column in the handler.
	if _, err := db.GetAuthCollection(collection); err == nil {
		return identity.TableName == collection
	}
	return true
}
