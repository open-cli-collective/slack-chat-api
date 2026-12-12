package files

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/open-cli-collective/slack-chat-api/internal/client"
	"github.com/open-cli-collective/slack-chat-api/internal/output"
)

func newUploadCmd() *cobra.Command {
	var title string
	cmd := &cobra.Command{
		Use:   "upload <path>",
		Short: "Upload a file without posting it",
		Long: `Upload a file to Slack without sharing it in any channel, and print its ID.

The file stays private to the uploader until a message refers to it, such as
a Block Kit image block with "slack_file": {"id": "<ID>"}, which shows the
picture in the message itself. To post a file as its own message, use
'slck messages send --file' instead.

The first line printed is "ID: <file ID>".`,
		Example: `  slck --profile work files upload poster.png
  slck --profile work files upload --title "Poster, second draft" poster.png`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runUpload(args[0], title, nil)
		},
	}
	cmd.Flags().StringVar(&title, "title", "", "File title (default: the file name); the same as 'messages send --file-title'")
	// The name 'messages send' gives the same option, so a guess from one
	// command works in the other.
	cmd.Flags().StringVar(&title, "file-title", "", "File title (same as --title)")
	_ = cmd.Flags().MarkHidden("file-title")
	return cmd
}

func runUpload(path, title string, c *client.Client) error {
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("cannot access file %s: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", path)
	}

	if c == nil {
		c, err = client.New()
		if err != nil {
			return err
		}
	}

	filename := filepath.Base(path)
	uploadResp, err := c.GetUploadURLExternal(filename, info.Size())
	if err != nil {
		return client.WrapError("get upload URL", err)
	}

	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("opening file %s: %w", path, err)
	}
	err = c.UploadFileToURL(uploadResp.UploadURL, f)
	_ = f.Close()
	if err != nil {
		return client.WrapError("upload file", err)
	}

	if title == "" {
		title = filename
	}
	files := []client.CompleteUploadExternalFile{{ID: uploadResp.FileID, Title: title}}
	if err := c.CompleteUploadExternal(files, "", "", ""); err != nil {
		return client.WrapError("complete upload", err)
	}

	output.Printf("ID: %s\n", uploadResp.FileID)
	output.Printf("Name: %s\n", filename)
	output.Printf("Size: %s\n", output.HumanSize(info.Size()))
	return nil
}
