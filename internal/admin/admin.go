// Package admin is the moderator's command line. It works on the database and files directly, so
// it runs beside the server with `docker exec guidehub guidehub admin ...`.
package admin

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/netip"
	"sort"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/bookorbit/story-guide-hub/internal/blobs"
	"github.com/bookorbit/story-guide-hub/internal/hub"
	"github.com/bookorbit/story-guide-hub/internal/store"
)

const usage = `guidehub admin <command>

Guides
  stats                         Counts of everything
  pending [-limit N]            Guides waiting for a moderator: held and hidden
  reports [-limit N]            Guides with open reports, most reported first
  show <guide>                  One guide in full
  approve <guide>               Make a held or hidden guide public and close its reports
  dismiss <guide>               Close a guide's reports; bring it back if reports hid it
  hide <guide> [reason]         Hide a guide until it is approved
  delete <guide> [reason]       Delete a guide for good; it and copies of it cannot come back

People (an account is a login, or id:<GitHub id> when a login has changed hands)
  ban <account> [-purge] [reason]       Stop an account from signing in; -purge deletes its guides
  ban-publisher <guide> [-purge] [reason]
                                        The same, for whoever published a guide
  unban <account>
  exempt <GitHub id>            Let an account younger than the minimum age sign in. The id of a
                                login is at https://api.github.com/users/<login>

Addresses
  ban-ip <ip|cidr> [-days N] [reason]
  unban-ip <ip|cidr>
  bans                          Address bans in force

Upkeep
  backup <path>                 Write a consistent copy of the database
`

type Tool struct {
	Store *store.Store
	Hub   *hub.Service
	Out   io.Writer
}

func New(st *store.Store, bl *blobs.Store, out io.Writer) *Tool {
	return &Tool{Store: st, Hub: hub.New(st, bl, hub.Config{}, slog.New(slog.NewTextHandler(io.Discard, nil))), Out: out}
}

var ErrUsage = errors.New("usage")

func (t *Tool) Run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		fmt.Fprint(t.Out, usage)
		return ErrUsage
	}
	command, rest := args[0], args[1:]
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	flags.SetOutput(t.Out)
	limit := flags.Int("limit", 50, "how many to list")
	purge := flags.Bool("purge", false, "delete every guide of the account")
	days := flags.Int("days", 0, "days the ban lasts; 0 is for good")
	if err := flags.Parse(interleave(rest)); err != nil {
		return ErrUsage
	}
	words := flags.Args()
	need := func(n int) error {
		if len(words) < n {
			fmt.Fprint(t.Out, usage)
			return ErrUsage
		}
		return nil
	}
	reason := func(from int, fallback string) string {
		if len(words) > from {
			return strings.Join(words[from:], " ")
		}
		return fallback
	}
	switch command {
	case "stats":
		return t.stats(ctx)
	case "pending":
		return t.pending(ctx, *limit)
	case "reports":
		return t.reports(ctx, *limit)
	case "show":
		if err := need(1); err != nil {
			return err
		}
		return t.show(ctx, words[0])
	case "approve":
		if err := need(1); err != nil {
			return err
		}
		return t.done(t.Hub.Approve(ctx, words[0]), "approved "+words[0])
	case "dismiss":
		if err := need(1); err != nil {
			return err
		}
		return t.done(t.Store.DismissReports(ctx, words[0]), "reports closed for "+words[0])
	case "hide":
		if err := need(1); err != nil {
			return err
		}
		return t.done(t.Store.Hide(ctx, words[0], reason(1, "moderator")), "hid "+words[0])
	case "delete":
		if err := need(1); err != nil {
			return err
		}
		return t.done(t.Hub.Delete(ctx, words[0], reason(1, "moderator")), "deleted "+words[0])
	case "ban", "ban-publisher":
		if err := need(1); err != nil {
			return err
		}
		user, err := t.account(ctx, command, words[0])
		if err != nil {
			return err
		}
		return t.ban(ctx, user, *purge, reason(1, "moderator"))
	case "unban":
		if err := need(1); err != nil {
			return err
		}
		user, err := t.account(ctx, command, words[0])
		if err != nil {
			return err
		}
		return t.done(t.Store.SetBanned(ctx, user.ID, false, ""), "unbanned "+oneLine(user.Login))
	case "exempt":
		if err := need(1); err != nil {
			return err
		}
		id, err := strconv.ParseInt(strings.TrimPrefix(words[0], "id:"), 10, 64)
		if err != nil || id <= 0 {
			return fmt.Errorf("%q is not a GitHub id: find it at https://api.github.com/users/<login>", words[0])
		}
		return t.done(t.Store.Exempt(ctx, id), fmt.Sprintf("GitHub account %d may sign in whatever its age", id))
	case "ban-ip":
		if err := need(1); err != nil {
			return err
		}
		prefix, err := parsePrefix(words[0])
		if err != nil {
			return err
		}
		var until *time.Time
		if *days > 0 {
			end := time.Now().Add(time.Duration(*days) * 24 * time.Hour)
			until = &end
		}
		return t.done(t.Store.BanIP(ctx, prefix, reason(1, "moderator"), until), "banned "+prefix.String()+" (in force within 30 seconds)")
	case "unban-ip":
		if err := need(1); err != nil {
			return err
		}
		prefix, err := parsePrefix(words[0])
		if err != nil {
			return err
		}
		removed, err := t.Store.UnbanIP(ctx, prefix)
		if err == nil && !removed {
			err = store.ErrNotFound
		}
		return t.done(err, "unbanned "+prefix.String())
	case "bans":
		return t.bans(ctx)
	case "backup":
		if err := need(1); err != nil {
			return err
		}
		return t.done(t.Store.Backup(ctx, words[0]), "database written to "+words[0])
	default:
		fmt.Fprint(t.Out, usage)
		return ErrUsage
	}
}

// interleave lets flags come after the words they go with, as in `ban someone -purge`.
func interleave(args []string) []string {
	var flags, words []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if strings.HasPrefix(arg, "-") && len(arg) > 1 {
			flags = append(flags, arg)
			if !strings.Contains(arg, "=") && (arg == "-limit" || arg == "--limit" || arg == "-days" || arg == "--days") && i+1 < len(args) {
				flags = append(flags, args[i+1])
				i++
			}
			continue
		}
		words = append(words, arg)
	}
	return append(flags, words...)
}

// account is the person a command names: by login, by GitHub id, or as the publisher of a guide.
func (t *Tool) account(ctx context.Context, command, value string) (*store.User, error) {
	if command == "ban-publisher" {
		return t.Store.UserOfGuide(ctx, value)
	}
	if id, ok := strings.CutPrefix(value, "id:"); ok {
		n, err := strconv.ParseInt(id, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("%q is not a GitHub id", id)
		}
		return t.Store.UserByGitHubID(ctx, n)
	}
	user, err := t.Store.UserByLogin(ctx, value)
	if errors.Is(err, store.ErrAmbiguous) {
		return nil, fmt.Errorf("%s: %w; use id:<GitHub id> or ban-publisher <guide>", value, err)
	}
	if errors.Is(err, store.ErrNotFound) {
		return nil, fmt.Errorf("%s: %w (they have never signed in)", value, err)
	}
	return user, err
}

// oneLine is a value as one printed line: no line breaks or control characters reach the
// moderator's terminal.
func oneLine(value string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) || r == 0x2028 || r == 0x2029 {
			return ' '
		}
		return r
	}, value)
}

func parsePrefix(value string) (netip.Prefix, error) {
	if prefix, err := netip.ParsePrefix(value); err == nil {
		return prefix.Masked(), nil
	}
	addr, err := netip.ParseAddr(value)
	if err != nil {
		return netip.Prefix{}, fmt.Errorf("%q is neither an address nor a CIDR", value)
	}
	return netip.PrefixFrom(addr.Unmap(), addr.Unmap().BitLen()), nil
}

func (t *Tool) done(err error, message string) error {
	if err != nil {
		return err
	}
	fmt.Fprintln(t.Out, message)
	return nil
}

func (t *Tool) table() *tabwriter.Writer {
	return tabwriter.NewWriter(t.Out, 0, 2, 2, ' ', 0)
}

func (t *Tool) stats(ctx context.Context) error {
	st, err := t.Store.Stats(ctx)
	if err != nil {
		return err
	}
	w := t.table()
	fmt.Fprintf(w, "people\t%d (%d banned)\n", st.Users, st.Banned)
	fmt.Fprintf(w, "books with a public guide\t%d\n", st.Books)
	var statuses []string
	for status := range st.ByStatus {
		statuses = append(statuses, string(status))
	}
	sort.Strings(statuses)
	for _, status := range statuses {
		fmt.Fprintf(w, "guides %s\t%d\n", status, st.ByStatus[store.Status(status)])
	}
	fmt.Fprintf(w, "stored\t%.1f MB\n", float64(st.StoredBytes)/(1<<20))
	fmt.Fprintf(w, "guides with open reports\t%d\n", st.OpenReports)
	fmt.Fprintf(w, "blocked fingerprints\t%d\n", st.Tombstones)
	return w.Flush()
}

func (t *Tool) list(guides []store.Guide) error {
	if len(guides) == 0 {
		fmt.Fprintln(t.Out, "nothing")
		return nil
	}
	w := t.table()
	fmt.Fprintln(w, "GUIDE\tSTATUS\tWHY\tPUBLISHER\tTITLE\tPUBLISHED")
	for _, g := range guides {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n", g.PublicID, g.Status, clip(g.StatusReason, 40), g.Publisher, clip(g.Title, 50), g.CreatedAt.Format("2006-01-02"))
	}
	return w.Flush()
}

func clip(s string, n int) string {
	r := []rune(oneLine(s))
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

func (t *Tool) pending(ctx context.Context, limit int) error {
	held, err := t.Store.GuidesWithStatus(ctx, store.Held, limit)
	if err != nil {
		return err
	}
	hidden, err := t.Store.GuidesWithStatus(ctx, store.Hidden, limit)
	if err != nil {
		return err
	}
	return t.list(append(held, hidden...))
}

func (t *Tool) reports(ctx context.Context, limit int) error {
	reports, err := t.Store.OpenReports(ctx, limit)
	if err != nil {
		return err
	}
	if len(reports) == 0 {
		fmt.Fprintln(t.Out, "nothing")
		return nil
	}
	w := t.table()
	fmt.Fprintln(w, "GUIDE\tSTATUS\tREPORTS\tWHY\tPUBLISHER\tTITLE")
	for _, r := range reports {
		var reasons []string
		for reason, n := range r.Reasons {
			reasons = append(reasons, fmt.Sprintf("%s×%d", reason, n))
		}
		sort.Strings(reasons)
		fmt.Fprintf(w, "%s\t%s\t%d\t%s\t%s\t%s\n", r.Guide.PublicID, r.Guide.Status, r.Open, strings.Join(reasons, " "), r.Guide.Publisher, clip(r.Guide.Title, 50))
	}
	return w.Flush()
}

func (t *Tool) show(ctx context.Context, publicID string) error {
	g, err := t.Store.GuideByPublicID(ctx, publicID)
	if err != nil {
		return err
	}
	w := t.table()
	rows := [][2]string{
		{"guide", g.PublicID}, {"book", g.BookPublicID}, {"status", string(g.Status)}, {"why", g.StatusReason},
		{"publisher", g.Publisher}, {"title", g.Title}, {"authors", strings.Join(g.Authors, ", ")},
		{"series", strings.TrimSpace(g.SeriesName + " " + g.SeriesIndex)}, {"isbns", strings.Join(g.ISBNs, ", ")},
		{"language", g.Language}, {"pipeline", g.Pipeline}, {"built", g.BuiltOn},
		{"models", strings.TrimSpace(g.ModelCareful + " " + g.ModelFast)}, {"coverage", fmt.Sprintf("%.0f%%", g.Coverage*100)},
		{"people/places/groups/terms", fmt.Sprintf("%d/%d/%d/%d", g.People, g.Places, g.Groups, g.Terms)},
		{"ties/summaries/chapters", fmt.Sprintf("%d/%d/%d", g.Ties, g.Summaries, g.Chapters)},
		{"bytes", fmt.Sprint(g.Bytes)}, {"file", g.FileHash}, {"content", g.ContentHash},
		{"downloads/worked for", fmt.Sprintf("%d/%d", g.Downloads, g.Confirmations)},
		{"published", g.CreatedAt.Format(time.RFC3339)}, {"app", g.AppVersion},
	}
	for _, row := range rows {
		fmt.Fprintf(w, "%s\t%s\n", row[0], oneLine(row[1]))
	}
	return w.Flush()
}

func (t *Tool) ban(ctx context.Context, user *store.User, purge bool, reason string) error {
	deleted, err := t.Hub.Ban(ctx, user, reason, purge)
	if err != nil {
		return err
	}
	fmt.Fprintf(t.Out, "banned %s (GitHub id %d) and signed them out\n", oneLine(user.Login), user.GitHubID)
	if purge {
		fmt.Fprintf(t.Out, "deleted %d guides\n", deleted)
	}
	return nil
}

func (t *Tool) bans(ctx context.Context) error {
	bans, err := t.Store.IPBans(ctx)
	if err != nil {
		return err
	}
	if len(bans) == 0 {
		fmt.Fprintln(t.Out, "nothing")
		return nil
	}
	w := t.table()
	fmt.Fprintln(w, "ADDRESSES\tUNTIL\tWHY")
	for _, ban := range bans {
		until := "for good"
		if ban.ExpiresAt != nil {
			until = ban.ExpiresAt.Format("2006-01-02 15:04")
		}
		fmt.Fprintf(w, "%s\t%s\t%s\n", ban.Prefix, until, oneLine(ban.Reason))
	}
	return w.Flush()
}
