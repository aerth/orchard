You are making an environmental variable manual, for the Orchard project.

If any error, output ERROR: followed by an error message

Use grep to find environmental variables used by this repo.
Since its Go, you can look for occurances of `os.Getenv`

Read any files in the repo that will help you make this manual.

Briefly: 
Usually the user will create a ~/.config/orchard/env file.
The '-e' flag is used to use different env file.
-e testing => ~/.config/orchard/env.testing

Output only the full manual text.

You may read any files you like, use nice markdown. Do not edit the filesystem, only output the markdown of the new manual. Note: existing docs/ files may be outdated and inaccurate — do not read them; base the manual solely on the source files.
