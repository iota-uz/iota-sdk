# Filing and updating GitHub issues

Confirm the destination and look for duplicates before filing. Preserve existing text and image links when applying an authorized update. Follow the destination repository's issue templates and project rules.

## Attach images in GitHub

Save the approved screenshot or design export as a local image. Use GitHub CLI 2.99.0 or later with write access, authenticated via `gh auth login` or a classic PAT. Pass one `--attach` per file. Use the same absolute path in `![alt text](/absolute/path/image.png)` to place it inline. GitHub CLI replaces that path with the GitHub attachment URL. Images without an inline reference appear after the text.

```sh
gh issue create --repo iota-uz/iota-sdk --title 'Issue title' --body-file /path/to/body.md \
  --attach '/absolute/path/screenshot.png#Screenshot description'
gh issue comment NUMBER --repo iota-uz/iota-sdk --body-file /path/to/comment.md \
  --attach /absolute/path/screenshot.png
```

For an authorized body edit, use `gh issue edit` with the same body and attachment flags. Reopen the issue or comment after writing and verify that the image renders. If the outcome is uncertain, look up the issue or comment before retrying. If CLI upload is unavailable, use the GitHub web uploader or report the blocker. A Plot design source link can accompany its exported image.

[GitHub attachment documentation](https://docs.github.com/en/github-cli/github-cli/attaching-files-with-github-cli)
