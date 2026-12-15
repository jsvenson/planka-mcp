package tools

import (
	"context"
	"net/url"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/sierikov/planka-mcp/internal/service"
)

type createCardInput struct {
	Board        string   `json:"board" jsonschema:"board to create the card on (ID, URL or name)"`
	List         string   `json:"list,omitempty" jsonschema:"list to put it in, by name or ID (default: the board's first active list)"`
	Title        string   `json:"title" jsonschema:"card title"`
	Description  string   `json:"description,omitempty" jsonschema:"card description (markdown)"`
	Labels       []string `json:"labels,omitempty" jsonschema:"labels, by name or ID; a name the board lacks is an error unless create_labels is set"`
	CreateLabels bool     `json:"create_labels,omitempty" jsonschema:"create the labels the board lacks, each in a colour picked from its name (default false, so a typo is not made into a new label)"`
	Assignees    []string `json:"assignees,omitempty" jsonschema:"people to assign, by name or ID; \"me\" is you"`
	Due          string   `json:"due,omitempty" jsonschema:"due date: YYYY-MM-DD, YYYY-MM-DD HH:MM or RFC 3339"`
	Position     string   `json:"position,omitempty" jsonschema:"top (default) or bottom of the list"`
}

type moveCardInput struct {
	Card     string `json:"card" jsonschema:"card ID, card URL, or title (or part of it)"`
	Board    string `json:"board,omitempty" jsonschema:"board to look for the card on when card is a title (ID, URL or name); it is not the destination"`
	List     string `json:"list" jsonschema:"destination list, by name or ID on the destination board, or archive; (archived) always means the archive, even on a board with a list called Archive"`
	ToBoard  string `json:"to_board,omitempty" jsonschema:"destination board when moving across boards (default: the card's own board)"`
	Position string `json:"position,omitempty" jsonschema:"top (default) or bottom of the list"`
}

type updateCardInput struct {
	Card            string   `json:"card" jsonschema:"card ID, card URL, or title (or part of it)"`
	Board           string   `json:"board,omitempty" jsonschema:"board to look on when card is a title (ID, URL or name)"`
	Title           *string  `json:"title,omitempty" jsonschema:"new title"`
	Description     *string  `json:"description,omitempty" jsonschema:"new description (markdown); it replaces the whole text, and an empty string clears it"`
	Due             *string  `json:"due,omitempty" jsonschema:"due date: YYYY-MM-DD, YYYY-MM-DD HH:MM or RFC 3339; an empty string clears it"`
	DueCompleted    *bool    `json:"due_completed,omitempty" jsonschema:"mark the due date done (true) or not done (false)"`
	AddLabels       []string `json:"add_labels,omitempty" jsonschema:"labels to add, by name or ID; a name the board lacks is an error unless create_labels is set"`
	CreateLabels    bool     `json:"create_labels,omitempty" jsonschema:"create the labels the board lacks, each in a colour picked from its name (default false, so a typo is not made into a new label)"`
	RemoveLabels    []string `json:"remove_labels,omitempty" jsonschema:"labels to remove, by name or ID"`
	AddAssignees    []string `json:"add_assignees,omitempty" jsonschema:"people to assign, by name or ID; \"me\" is you"`
	RemoveAssignees []string `json:"remove_assignees,omitempty" jsonschema:"people to unassign, by name or ID"`
	Stopwatch       string   `json:"stopwatch,omitempty" jsonschema:"start, stop or reset the card's stopwatch"`
}

type deleteCardInput struct {
	Card  string `json:"card" jsonschema:"card ID, card URL, or title (or part of it)"`
	Board string `json:"board,omitempty" jsonschema:"board to look on when card is a title (ID, URL or name)"`
}

// writeOut is a card after a write, with its web link. CreatedLabels names
// the labels the write had to create.
type writeOut struct {
	Card          linkedCardLine `json:"card"`
	CreatedLabels []string       `json:"created_labels,omitempty"`
}

// linkedCardLine is a card line with the card's web link.
type linkedCardLine struct {
	cardLine
	URL string `json:"url,omitempty"`
}

func toWriteOut(r *service.WriteResult, links cardLinks) writeOut {
	card := linkedCardLine{cardLine: toCardLine(r.Card), URL: links.url(r.Card.ID)}
	return writeOut{Card: card, CreatedLabels: r.CreatedLabels}
}

// cardLinks is the address people open Planka at; url builds a card's web
// link from it. An empty one makes no links.
type cardLinks string

func (b cardLinks) url(cardID string) string {
	if b == "" || cardID == "" {
		return ""
	}
	return strings.TrimRight(string(b), "/") + "/cards/" + url.PathEscape(cardID)
}

// zoneNote is appended to a due parameter's text, so the model knows the zone
// even when its client does not pass on the server's instructions.
func zoneNote(zone string) string {
	return "; a date or time without an offset is in " + zone + ", the server's time zone"
}

// registerCardWriteTools adds the tools that create, change and delete cards.
func registerCardWriteTools(server *mcp.Server, cards CardService, zone string, links cardLinks) {
	createSchema := inputSchema[createCardInput](map[string][]string{"position": service.Positions})
	createSchema.Properties["due"].Description += zoneNote(zone)
	updateSchema := inputSchema[updateCardInput](map[string][]string{"stopwatch": service.StopwatchActions})
	updateSchema.Properties["due"].Description += zoneNote(zone)

	addTool(server, &mcp.Tool{
		Name:  "create_card",
		Title: "Create card",
		Description: "Use this to add a new card to a Planka list. " +
			"Returns the new card as a compact line with its web url, plus created_labels when create_labels made labels the board lacked.",
		Annotations: additive,
		InputSchema: createSchema,
	}, createCard(cards, links))

	addTool(server, &mcp.Tool{
		Name:  "move_card",
		Title: "Move card",
		Description: "Use this to change a Planka card's status by moving it to another list, or to the archive with list=archive. " +
			"board only narrows the search for the card; to_board is the destination. Returns the card as a compact line with its web url.",
		Annotations: idempotent,
		InputSchema: inputSchema[moveCardInput](map[string][]string{"position": service.Positions}),
	}, moveCard(cards, links))

	addTool(server, &mcp.Tool{
		Name:  "update_card",
		Title: "Update card",
		Description: "Use this to edit a Planka card's title, description, due date, labels, assignees or stopwatch. " +
			"Fields left out or null stay as they are, and an empty string clears description or due; " +
			"description replaces the whole text, so to add to it or change part of it use edit_description; a text with an [inline image ...] placeholder from get_card is refused, as it would delete the image. " +
			"Returns the card as a compact line with its web url, plus created_labels when create_labels made labels the board lacked.",
		Annotations: idempotent,
		InputSchema: updateSchema,
	}, updateCard(cards, links))

	addTool(server, &mcp.Tool{
		Name:  "delete_card",
		Title: "Delete card",
		Description: "Use this only when a Planka card must be gone: it permanently deletes; to keep it, move it to the archive with move_card list=archive. " +
			"Returns the deleted card's id and title.",
		Annotations: destructive,
	}, deleteCard(cards))
}

func createCard(cards CardService, links cardLinks) func(context.Context, *mcp.CallToolRequest, createCardInput) (*mcp.CallToolResult, any, error) {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in createCardInput) (*mcp.CallToolResult, any, error) {
		res, err := cards.Create(ctx, service.CreateCard{
			Board: in.Board, List: in.List, Title: in.Title, Description: in.Description,
			Labels: in.Labels, CreateLabels: in.CreateLabels, Assignees: in.Assignees, Due: in.Due, Position: in.Position,
		})
		if err != nil {
			return errorResult(err)
		}
		return jsonResult(toWriteOut(res, links))
	}
}

func moveCard(cards CardService, links cardLinks) func(context.Context, *mcp.CallToolRequest, moveCardInput) (*mcp.CallToolResult, any, error) {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in moveCardInput) (*mcp.CallToolResult, any, error) {
		res, err := cards.Move(ctx, service.MoveCard{
			Card: service.CardRef{Ref: in.Card, Board: in.Board}, List: in.List, ToBoard: in.ToBoard, Position: in.Position,
		})
		if err != nil {
			return errorResult(err)
		}
		return jsonResult(toWriteOut(res, links))
	}
}

func updateCard(cards CardService, links cardLinks) func(context.Context, *mcp.CallToolRequest, updateCardInput) (*mcp.CallToolResult, any, error) {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in updateCardInput) (*mcp.CallToolResult, any, error) {
		if err := refusePlaceholders(in.Description); err != nil {
			return errorResult(err)
		}
		res, err := cards.Update(ctx, service.UpdateCard{
			Card:  service.CardRef{Ref: in.Card, Board: in.Board},
			Title: in.Title, Description: in.Description, Due: in.Due, DueCompleted: in.DueCompleted,
			AddLabels: in.AddLabels, RemoveLabels: in.RemoveLabels, CreateLabels: in.CreateLabels,
			AddAssignees: in.AddAssignees, RemoveAssignees: in.RemoveAssignees,
			Stopwatch: in.Stopwatch,
		})
		if err != nil {
			return errorResult(err)
		}
		return jsonResult(toWriteOut(res, links))
	}
}

func deleteCard(cards CardService) func(context.Context, *mcp.CallToolRequest, deleteCardInput) (*mcp.CallToolResult, any, error) {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in deleteCardInput) (*mcp.CallToolResult, any, error) {
		card, err := cards.Delete(ctx, service.CardRef{Ref: in.Card, Board: in.Board})
		if err != nil {
			return errorResult(err)
		}
		return jsonResult(deletedOut{Deleted: card.ID, Title: card.Title})
	}
}
