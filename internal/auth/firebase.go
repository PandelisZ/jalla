// Package auth provides Firebase authentication functionality.
package auth

import (
	"context"
	"fmt"

	firebase "firebase.google.com/go/v4"
	"firebase.google.com/go/v4/auth"
)

// FirebaseAuth provides Firebase authentication capabilities.
type FirebaseAuth struct {
	client    *auth.Client
	projectID string
}

// NewFirebaseAuth creates a new FirebaseAuth instance with the given project ID.
// It initializes the Firebase app and obtains an auth client.
func NewFirebaseAuth(ctx context.Context, projectID string) (*FirebaseAuth, error) {
	if projectID == "" {
		return nil, fmt.Errorf("firebase project ID is required")
	}

	app, err := firebase.NewApp(ctx, &firebase.Config{
		ProjectID: projectID,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to initialize firebase app: %w", err)
	}

	client, err := app.Auth(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get firebase auth client: %w", err)
	}

	return &FirebaseAuth{
		client:    client,
		projectID: projectID,
	}, nil
}

// VerifyToken verifies a Firebase ID token and returns the decoded token.
func (fa *FirebaseAuth) VerifyToken(ctx context.Context, token string) (*auth.Token, error) {
	if token == "" {
		return nil, fmt.Errorf("token is required")
	}

	t, err := fa.client.VerifyIDToken(ctx, token)
	if err != nil {
		return nil, fmt.Errorf("failed to verify id token: %w", err)
	}

	return t, nil
}

// VerifySessionCookie verifies a Firebase session cookie and returns the decoded token.
func (fa *FirebaseAuth) VerifySessionCookie(ctx context.Context, cookie string) (*auth.Token, error) {
	if cookie == "" {
		return nil, fmt.Errorf("cookie is required")
	}

	t, err := fa.client.VerifySessionCookie(ctx, cookie)
	if err != nil {
		return nil, fmt.Errorf("failed to verify session cookie: %w", err)
	}

	return t, nil
}

// GetUser retrieves a user record by their UID.
func (fa *FirebaseAuth) GetUser(ctx context.Context, uid string) (*auth.UserRecord, error) {
	if uid == "" {
		return nil, fmt.Errorf("uid is required")
	}

	user, err := fa.client.GetUser(ctx, uid)
	if err != nil {
		return nil, fmt.Errorf("failed to get user: %w", err)
	}

	return user, nil
}

// Client returns the underlying auth client for advanced use cases.
func (fa *FirebaseAuth) Client() *auth.Client {
	return fa.client
}

// ProjectID returns the Firebase project ID.
func (fa *FirebaseAuth) ProjectID() string {
	return fa.projectID
}
