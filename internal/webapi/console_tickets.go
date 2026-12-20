package webapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/i18n"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/2025STELLU/MagnetarWiki/internal/wikijson"
)

// TicketsPrefix is the JSON API root for the console ticket queue
// (user tickets and membership applications).
const TicketsPrefix = "/pw-api/console/tickets/"

// ConsoleTickets serves the ticket/application handling page of the new console.
// Wiring (mux registration) is done by the parent; this file only defines
// the handler.
type ConsoleTickets struct {
	deps Deps
	next http.Handler
}

var _ http.Handler = (*ConsoleTickets)(nil)

func NewConsoleTickets(d Deps, next http.Handler) *ConsoleTickets {
	return &ConsoleTickets{deps: d, next: next}
}

func (h *ConsoleTickets) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rest, ok := strings.CutPrefix(r.URL.Path, TicketsPrefix)
	if !ok {
		h.next.ServeHTTP(w, r)
		return
	}
	loc := h.deps.Bundle.For(r.Context())
	head, _, _ := strings.Cut(rest, "/")
	switch {
	case head == "list" && r.Method == http.MethodGet:
		h.list(w, r, loc)
	case head == "detail" && r.Method == http.MethodGet:
		h.detail(w, r, loc)
	case head == "reply" && r.Method == http.MethodPost:
		h.reply(w, r, loc)
	case head == "handle" && r.Method == http.MethodPost:
		h.handle(w, r, loc)
	default:
		h.next.ServeHTTP(w, r)
	}
}

// ticketPerm picks the permission guarding a ticket kind, mirroring the old
// admin screens: tickets need ViewUserTickets, membership applications need
// ReviewMembershipApplications.
func ticketPerm(kind string) string {
	if kind == db.MembershipApplyKind {
		return perms.ReviewMembershipApplications
	}
	return perms.ViewUserTickets
}

// ticketScreenName mirrors the old admin's screen slugs for the action log.
func ticketScreenName(kind string) string {
	if kind == db.MembershipApplyKind {
		return "membership-applications"
	}
	return "tickets"
}

// apiTicketKind maps the console tab to the stored ticket kind.
func apiTicketKind(tab string) (string, bool) {
	switch tab {
	case "ticket":
		return db.TicketKind, true
	case "application":
		return db.MembershipApplyKind, true
	default:
		return "", false
	}
}

// apiTicketStatus maps the console tab to the stored ticket status.
// "all" (and anything unknown) means no filter.
func apiTicketStatus(tab string) string {
	switch tab {
	case db.TicketPending, db.TicketApproved, db.TicketRejected, db.TicketClosed:
		return tab
	default:
		return ""
	}
}

func ticketListJSON(rows []db.TicketRow, total int) wikijson.Object {
	items := make(wikijson.Array, 0, len(rows))
	for _, t := range rows {
		items = append(items, wikijson.Object{
			{Key: "id", Value: t.ID},
			{Key: "kind", Value: t.Kind},
			{Key: "author", Value: t.Author},
			{Key: "subject", Value: t.Subject},
			{Key: "status", Value: t.Status},
			{Key: "created_at", Value: t.CreatedAt.Format(time.RFC3339)},
		})
	}
	return wikijson.Object{
		{Key: "items", Value: items},
		{Key: "total", Value: total},
	}
}

func (h *ConsoleTickets) list(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer) {
	q := r.URL.Query()
	kind, ok := apiTicketKind(q.Get("type"))
	if !ok {
		// Check sign-in before reporting an invalid ticket kind.
		if auth.FromContext(r.Context()) == nil {
			writeJSON(w, http.StatusUnauthorized, field("error", loc.T("api-login-required")))
			return
		}
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
		return
	}
	if !h.deps.consoleAllowed(w, r, loc, ticketPerm(kind)) {
		return
	}
	status := apiTicketStatus(q.Get("status"))
	limit := 20
	if n, err := strconv.Atoi(q.Get("limit")); err == nil && n > 0 && n <= 100 {
		limit = n
	}
	offset := 0
	if n, err := strconv.Atoi(q.Get("offset")); err == nil && n >= 0 {
		offset = n
	}
	rows, total, err := h.deps.DB.AdminTickets(r.Context(), siteID(r.Context()), kind, status, limit, offset)
	if err != nil {
		h.deps.log().Error("list tickets", "err", err)
		writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
		return
	}
	body, err := wikijson.Marshal(ticketListJSON(rows, total))
	if err != nil {
		h.deps.log().Error("marshal ticket list", "err", err)
		writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
		return
	}
	writeJSON(w, http.StatusOK, body)
}

// ticketMessagesJSON builds the conversation flow for the frontend from the
// stored body (submitter) and reply (admin). There is no separate message
// table; these two fields are the whole history.
func ticketMessagesJSON(t db.TicketRow) wikijson.Array {
	out := make(wikijson.Array, 0, 2)
	out = append(out, wikijson.Object{
		{Key: "sender_name", Value: t.Author},
		{Key: "body", Value: t.Body},
		{Key: "created_at", Value: t.CreatedAt.Format(time.RFC3339)},
	})
	if strings.TrimSpace(t.Reply) != "" {
		at := t.CreatedAt.Format(time.RFC3339)
		if t.ReviewedAt != nil {
			at = t.ReviewedAt.Format(time.RFC3339)
		}
		who := t.ReviewedBy
		if who == "" {
			who = "admin"
		}
		out = append(out, wikijson.Object{
			{Key: "sender_name", Value: who},
			{Key: "body", Value: t.Reply},
			{Key: "created_at", Value: at},
		})
	}
	return out
}

func ticketDetailJSON(t db.TicketRow) wikijson.Object {
	var reviewedAt any
	if t.ReviewedAt != nil {
		reviewedAt = t.ReviewedAt.Format(time.RFC3339)
	}
	var grantedID any
	if t.GrantedID != nil {
		grantedID = *t.GrantedID
	}
	return wikijson.Object{
		{Key: "id", Value: t.ID},
		{Key: "kind", Value: t.Kind},
		{Key: "author", Value: t.Author},
		{Key: "subject", Value: t.Subject},
		{Key: "body", Value: t.Body},
		{Key: "source_page", Value: t.SourcePage},
		{Key: "status", Value: t.Status},
		{Key: "admin_notes", Value: t.AdminNotes},
		{Key: "reply", Value: t.Reply},
		{Key: "messages", Value: ticketMessagesJSON(t)},
		{Key: "created_at", Value: t.CreatedAt.Format(time.RFC3339)},
		{Key: "reviewed_at", Value: reviewedAt},
		{Key: "reviewed_by", Value: t.ReviewedBy},
		{Key: "granted_role_id", Value: grantedID},
	}
}

func (h *ConsoleTickets) detail(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer) {
	id, err := strconv.ParseInt(r.URL.Query().Get("id"), 10, 64)
	if err != nil || id <= 0 {
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
		return
	}
	row, err := h.deps.DB.AdminTicket(r.Context(), siteID(r.Context()), id)
	if err != nil {
		h.deps.log().Error("read ticket", "id", id, "err", err)
		writeJSON(w, http.StatusNotFound, field("error", loc.T("api-page-not-found")))
		return
	}
	granted, ok := h.deps.consoleGrants(w, r, loc, nil, ticketPerm(row.Kind))
	if !ok {
		return
	}
	detail := ticketDetailJSON(row)
	if row.Kind == db.MembershipApplyKind && granted.Has(perms.ManagePermissions) && row.AuthorID != nil {
		choices, err := h.roleChoices(r.Context(), row)
		if err != nil {
			h.deps.log().Error("ticket role choices", "err", err)
			writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
			return
		}
		detail = append(detail, wikijson.Field{Key: "grantable_roles", Value: choices})
	}
	body, err := wikijson.Marshal(wikijson.Object{{Key: "ticket", Value: detail}})
	if err != nil {
		h.deps.log().Error("marshal ticket detail", "err", err)
		writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
		return
	}
	writeJSON(w, http.StatusOK, body)
}

func (h *ConsoleTickets) roleChoices(ctx context.Context, row db.TicketRow) (wikijson.Array, error) {
	choices, err := h.deps.DB.ConsoleTicketRoleChoices(ctx, siteID(ctx), *row.AuthorID, auth.FromContext(ctx))
	if err != nil {
		return nil, err
	}
	out := make(wikijson.Array, 0, len(choices))
	for _, role := range choices {
		out = append(out, wikijson.Object{{Key: "id", Value: role.ID}, {Key: "name", Value: role.Label()}})
	}
	return out, nil
}

func readTicketBody(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer, v any) bool {
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxParsed))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
		return false
	}
	if err := json.Unmarshal(raw, v); err != nil {
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
		return false
	}
	return true
}

// ticketWorthTelling mirrors the old admin's worthTelling: only ping the
// submitter when something actually changed and it wasn't their own action.
func ticketWorthTelling(to *int64, by int64, beforeStatus, beforeReply, afterStatus, afterReply string) bool {
	if to == nil || *to == by || afterStatus == db.TicketPending {
		return false
	}
	return afterStatus != beforeStatus || afterReply != beforeReply
}

func (h *ConsoleTickets) tellSubmitter(ctx context.Context, row db.TicketRow, by int64, status, reply string) {
	if !ticketWorthTelling(row.AuthorID, by, row.Status, row.Reply, status, reply) {
		return
	}
	meta, err := wikijson.Marshal(wikijson.Object{
		{Key: "kind", Value: row.Kind},
		{Key: "ticket_id", Value: row.ID},
		{Key: "subject", Value: row.Subject},
		{Key: "status", Value: status},
		{Key: "reply", Value: reply},
	})
	if err == nil {
		err = h.deps.DB.SendNotification(ctx, siteID(ctx), db.NotifyTicketResult, meta, []int64{*row.AuthorID}, time.Now())
	}
	if err != nil {
		h.deps.log().Error("tell the submitter", "kind", row.Kind, "id", row.ID, "err", err)
	}
}

type replyTicketBody struct {
	ID      int64  `json:"id"`
	Message string `json:"message"`
}

// reply records an admin reply without changing the ticket status.
func (h *ConsoleTickets) reply(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer) {
	ctx := r.Context()
	if consoleWriteSite(w, r, loc) == nil {
		return
	}
	var body replyTicketBody
	if !readTicketBody(w, r, loc, &body) || body.ID <= 0 {
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
		return
	}
	row, err := h.deps.DB.AdminTicket(ctx, siteID(ctx), body.ID)
	if err != nil {
		writeJSON(w, http.StatusNotFound, field("error", loc.T("api-page-not-found")))
		return
	}
	if !h.deps.consoleAllowed(w, r, loc, ticketPerm(row.Kind)) {
		return
	}
	message := strings.TrimSpace(body.Message)
	if message == "" || len(message) > 2000 {
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
		return
	}
	mine := auth.FromContext(ctx)
	if mine == nil {
		writeJSON(w, http.StatusUnauthorized, field("error", loc.T("api-login-required")))
		return
	}
	// Keep status/notes/grant as they are; only the reply changes.
	if err := h.deps.DB.ReplyConsoleTicket(ctx, siteID(ctx), row.ID, message, mine.ID, time.Now()); err != nil {
		h.deps.log().Error("reply ticket", "id", row.ID, "err", err)
		writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
		return
	}
	h.tellSubmitter(ctx, row, mine.ID, row.Status, message)
	logAdminAction(ctx, h.deps, db.AdminChanged, ticketScreenName(row.Kind), row.ID, row.Subject)
	writeOK(w, loc)
}

type handleTicketBody struct {
	ID          int64  `json:"id"`
	Action      string `json:"action"`
	Note        string `json:"note"`
	GrantedRole *int64 `json:"granted_role_id"`
}

// handle closes, decides or reopens a ticket/application.
func (h *ConsoleTickets) handle(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer) {
	ctx := r.Context()
	if consoleWriteSite(w, r, loc) == nil {
		return
	}
	var body handleTicketBody
	if !readTicketBody(w, r, loc, &body) || body.ID <= 0 {
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
		return
	}
	var status string
	switch body.Action {
	case "approve":
		status = db.TicketApproved
	case "reject":
		status = db.TicketRejected
	case "close":
		status = db.TicketClosed
	case "reopen":
		status = db.TicketPending
	default:
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
		return
	}
	row, err := h.deps.DB.AdminTicket(ctx, siteID(ctx), body.ID)
	if err != nil {
		writeJSON(w, http.StatusNotFound, field("error", loc.T("api-page-not-found")))
		return
	}
	granted, ok := h.deps.consoleGrants(w, r, loc, nil, ticketPerm(row.Kind))
	if !ok {
		return
	}
	mine := auth.FromContext(ctx)
	if mine == nil {
		writeJSON(w, http.StatusUnauthorized, field("error", loc.T("api-login-required")))
		return
	}
	if body.Action == "reopen" {
		changed, err := h.deps.DB.ReopenConsoleTicket(ctx, siteID(ctx), row.ID)
		if err != nil {
			h.deps.log().Error("reopen ticket", "id", row.ID, "err", err)
			writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
			return
		}
		if changed {
			logAdminAction(ctx, h.deps, db.AdminChanged, ticketScreenName(row.Kind), row.ID, db.TicketPending)
		}
		writeOK(w, loc)
		return
	}
	if body.GrantedRole != nil && (body.Action != "approve" || row.Kind != db.MembershipApplyKind ||
		!granted.Has(perms.ManagePermissions)) {
		writeJSON(w, http.StatusForbidden, field("error", loc.T("api-forbidden")))
		return
	}
	note := strings.TrimSpace(body.Note)
	if len(note) > 2000 {
		note = note[:2000]
	}
	if err := h.deps.DB.DecideConsoleTicket(ctx, siteID(ctx), row.ID, status, note, mine, body.GrantedRole, time.Now()); err != nil {
		if errors.Is(err, db.ErrConsoleTicketGrant) {
			writeJSON(w, http.StatusForbidden, field("error", loc.T("api-forbidden")))
			return
		}
		if errors.Is(err, db.ErrNotFound) {
			writeJSON(w, http.StatusNotFound, field("error", loc.T("api-page-not-found")))
			return
		}
		h.deps.log().Error("handle ticket", "id", row.ID, "err", err)
		writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
		return
	}
	h.tellSubmitter(ctx, row, mine.ID, status, row.Reply)
	logAdminAction(ctx, h.deps, db.AdminChanged, ticketScreenName(row.Kind), row.ID, status)
	writeOK(w, loc)
}
