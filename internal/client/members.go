package client

import (
	"context"
	"net/http"
	"time"
)

// Member is one user of the organization.
type Member struct {
	UID                   string     `json:"uid"`
	UserUID               string     `json:"userUid"`
	Email                 string     `json:"email"`
	Name                  string     `json:"name,omitempty"`
	AvatarURL             string     `json:"avatarUrl,omitempty"`
	Role                  string     `json:"role"`
	JoinedAt              time.Time  `json:"joinedAt"`
	CreatedAt             time.Time  `json:"createdAt"`
	LastSessionActivityAt *time.Time `json:"lastSessionActivityAt,omitempty"`
	LastTokenActivityAt   *time.Time `json:"lastTokenActivityAt,omitempty"`
}

// ListMembers lists the members of the organization.
func (c *Client) ListMembers(ctx context.Context) ([]Member, error) {
	var out struct {
		Data []Member `json:"data"`
	}

	return out.Data, c.do(ctx, http.MethodGet, c.orgPath("members"), nil, &out)
}

// GetMember reads one member by membership uid (not user uid).
func (c *Client) GetMember(ctx context.Context, uid string) (*Member, error) {
	var out Member

	return &out, c.do(ctx, http.MethodGet, c.orgPath("members", uid), nil, &out)
}

// AddMember adds an existing SolidPing user to the organization by email.
func (c *Client) AddMember(ctx context.Context, body Payload) (*Member, error) {
	var out Member

	return &out, c.do(ctx, http.MethodPost, c.orgPath("members"), body, &out)
}

// UpdateMember changes the role of a member.
func (c *Client) UpdateMember(ctx context.Context, uid string, body Payload) (*Member, error) {
	var out Member

	return &out, c.do(ctx, http.MethodPatch, c.orgPath("members", uid), body, &out)
}

// RemoveMember removes a member from the organization.
func (c *Client) RemoveMember(ctx context.Context, uid string) error {
	return c.do(ctx, http.MethodDelete, c.orgPath("members", uid), nil, nil)
}

// Invitation is a pending invitation of the organization, as the list returns
// it: the token and the invite URL are shown once, at creation, and never
// again.
type Invitation struct {
	UID       string    `json:"uid"`
	Email     string    `json:"email"`
	Role      string    `json:"role"`
	ExpiresAt time.Time `json:"expiresAt"`
	CreatedAt time.Time `json:"createdAt"`
}

// InviteCreation is the response of a created invitation, with the one-time
// token and invite URL.
type InviteCreation struct {
	UID       string    `json:"uid"`
	Token     string    `json:"token"`
	Email     string    `json:"email"`
	Role      string    `json:"role"`
	InviteURL string    `json:"inviteUrl"`
	ExpiresAt time.Time `json:"expiresAt"`
	EmailSent bool      `json:"emailSent"`
}

// ListInvitations lists the pending invitations of the organization.
func (c *Client) ListInvitations(ctx context.Context) ([]Invitation, error) {
	var out struct {
		Data []Invitation `json:"data"`
	}

	return out.Data, c.do(ctx, http.MethodGet, c.orgPath("invitations"), nil, &out)
}

// CreateInvitation invites an email into the organization.
func (c *Client) CreateInvitation(ctx context.Context, body Payload) (*InviteCreation, error) {
	var out InviteCreation

	return &out, c.do(ctx, http.MethodPost, c.orgPath("invitations"), body, &out)
}

// DeleteInvitation revokes a pending invitation.
func (c *Client) DeleteInvitation(ctx context.Context, uid string) error {
	return c.do(ctx, http.MethodDelete, c.orgPath("invitations", uid), nil, nil)
}
