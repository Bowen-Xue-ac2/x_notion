package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/Bowen-Xue-ac2/x_notion/internal/api"
	"github.com/Bowen-Xue-ac2/x_notion/internal/console"
	"github.com/spf13/cobra"
)

func (a *App) mkdirCommand(opt *options) *cobra.Command {
	var parent string
	var apply bool
	cmd := &cobra.Command{
		Use:   "mkdir TITLE...",
		Short: "Create an empty subnote under the current page",
		Long:  "Create an empty subnote immediately at the interactive prompt. Standalone, piped and JSON commands preview unless you pass --apply.",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			title := strings.TrimSpace(strings.Join(args, " "))
			if err := api.ValidateTitle(title); err != nil {
				return err
			}
			if parent == "." && len(a.path) == 0 {
				return errors.New("choose a parent with cd NUMBER or mkdir --parent PAGE TITLE")
			}
			id, err := a.resolve(parent)
			if err != nil {
				return err
			}
			if !apply && (!a.loop || !a.TTY || opt.json) {
				if opt.json {
					return json.NewEncoder(a.Out).Encode(map[string]any{"preview": true, "parent_id": id, "title": title})
				}
				fmt.Fprintf(a.Out, "Preview only · create %q under %s · add --apply to submit.\n", console.Safe(title), id)
				return nil
			}
			c, err := a.service()
			if err != nil {
				return err
			}
			page, err := c.CreatePage(cmd.Context(), id, title)
			if err != nil {
				return err
			}
			ref := page.ID
			if v := a.listing; v != nil && v.browse {
				if listed, _ := api.PageID(v.page); listed == id {
					// Keep existing numbers stable without waiting for Notion to reindex.
					a.recent = append(a.recent, page)
					ref = strconv.Itoa(len(a.recent))
				}
			}
			if opt.json {
				return json.NewEncoder(a.Out).Encode(page)
			}
			fmt.Fprintln(a.Out, a.Paint("114", "Created"), titleOf(page), page.ID)
			if a.loop {
				fmt.Fprintln(a.Out, "  "+a.shortcuts("cd "+ref, "enter", "vim "+ref, "edit"))
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&parent, "parent", ".", "parent page ID, URL, or listed number or title")
	cmd.Flags().BoolVar(&apply, "apply", false, "create the page instead of previewing")
	return cmd
}
