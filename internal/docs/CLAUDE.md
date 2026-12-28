# API docs
- `openapi.json` gives example search values only in descriptions. Swagger UI
  copies a parameter's `example` into its input field, so a search with both
  fields empty would need them cleared first.
- `minLength` applies to the raw value, so it is safe to declare. `maxLength`
  is not: the server trims whitespace before it checks the 50-character limit.
- Only Swagger UI's main bundle is stored. `StandaloneLayout` needs a preset
  file that is not here.
- Never edit or format the files in `swagger-ui/`. They must stay identical to
  the release named in `README.md`.
