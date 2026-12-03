package scriptparse

const jsonOutputCritical = `Your entire reply must be one raw JSON object parseable by json.Unmarshal().
- Start with { and end with }.
- No markdown fences, no preamble, no explanation, no English meta-commentary.
- Begin your reply with { — do not plan or reason before the JSON.
- Keep each string value concise (one line where possible).`

const jsonSchemaInstruction = `Replace every <…> in the schema with real content from the user message. The <…> text describes each field — do not copy it literally.`
