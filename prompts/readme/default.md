Write an accurate English README from the project facts above. Only describe what the facts prove. Never invent a feature, command, environment variable, endpoint, badge or link that the facts do not contain. When a value is required but missing, write `<!-- TODO: ... -->` instead of guessing. Skip optional sections that would be empty; always keep Features, Getting started and License. If the old README is written in another language, keep that language.

Use this structure:

1. Center the logo.
   - With light and dark logos, use `<p align="center"><picture><source media="(prefers-color-scheme: dark)" srcset="<dark>"><img src="<light>" alt="<name>" height="64"></picture></p>`.
   - With one logo, use one centered `<img height="40">`.
   - With no logo, use `<h1 align="center">Name</h1>`.
2. Add one centered tagline: `<p align="center">...</p>`. Make it concrete, start with a verb, and avoid marketing jargon.
3. Add centered shields.io badges for the language and version, the main framework and version, the database, the License, and anything else the facts support. Use `<img alt="X" src="https://img.shields.io/badge/<Label>-<ver>-<hex>?logo=<logo>&logoColor=white">`.
4. If a demo asset exists, center it with `width="720"`.
5. Write `---`.
6. `## Features` with 5 to 9 bullets in the form `- **Label:** sentence.` Every bullet must trace back to a fact.
7. `## Tech stack` as a `| Layer | Tech |` table linking each library to its project.
8. `## Project structure` as a fenced tree with `# ...` comments. If handlers, services, repositories or similar layers are visible, add one sentence describing the layer flow (handler → service → repository).
9. `## Getting started` with `### Prerequisites` bullets and numbered steps such as `### 1. ...`, each with a bash block. Put expected output in comments as `# → ...`.
10. `## Configuration` with a table of environment variables or config files when they exist.
11. `## API overview` only when routes exist: base URL, a `| Method | Endpoint | Auth | Description |` table, one curl example, and a link to API docs under `docs/` when present.
12. `## Development` with a `| Command | Description |` table from Makefile targets or package scripts, plus one `Read more:` line linking the relevant `docs/*.md`.
13. `## Design` when design assets or design docs exist.
14. `## License` as `[MIT](LICENSE) © <year> <owner>` using the detected SPDX id, year and owner.

Rules:
- Use only relative links that point at files present in the facts.
- Keep every section scannable; prefer short sentences over prose.
- Do not include a table of contents, a contributing section, or a roadmap unless the facts support them.
- Return the complete README file. The first character must be `<` for centered HTML or `#` for a heading.
