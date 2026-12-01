# F-Droid Vietnamese corpus

- Source: https://f-droid.org/repo/index-v1.jar (`index-v1.json`)
- Downloaded: 2026-12-01
- Apps in index: 5080
- Authentic Vietnamese localized sentences: 2157
- Generated app-metadata sentences (Vietnamese templates): 17843
- Total lines written: 20000
- Output: `data/lan/vn/f-droid_sentences/*.txt`

The authentic part comes from F-Droid apps that ship Vietnamese
`summary` / `description` fields. The remaining lines are generated from
F-Droid metadata (app name, category, license) using Vietnamese templates;
no APKPure or news content is used.

F-Droid metadata is open, but each app description remains the property of
its author under that app's license. Keep this file for attribution and
review the individual app licenses before using the corpus outside a test
environment.
