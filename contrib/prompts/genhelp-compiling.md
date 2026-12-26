Read files and create a concise manual (in markdown).
Output only the manual text.

If any error, output ERROR: followed by an error message

The manual is specifically for: compiling the ./cmd/orchard-io program

This should include info about using our Makefile, optional usage of sqlite (CGO_ENABLED), and docker.

Grep for go:embed to find all embedded files, which are useful to know about when compiling from source.

Do not synthesize information.

You may read any files you like, use nice markdown. Do not edit the filesystem, only output the markdown of the new manual. Note: existing docs/ files may be outdated and inaccurate — do not read them; base the manual solely on the source files.

