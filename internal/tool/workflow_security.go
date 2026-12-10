package tool

// securityJob runs Koala's audit when the runner has it and gitleaks otherwise.
const securityJob = `  security:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
        with:
          fetch-depth: 0
      - id: koala
        name: Koala security
        run: |
          if command -v koala >/dev/null 2>&1; then
            koala security --history && echo "ran=true" >> "$GITHUB_OUTPUT"
          fi
      - name: Gitleaks
        if: steps.koala.outputs.ran != 'true'
        uses: gitleaks/gitleaks-action@v2
        env:
          GITHUB_TOKEN: ${{ secrets.GITHUB_TOKEN }}
`

// addSecurityJob appends the job to every plan that checks code.
func addSecurityJob(plans []workflowPlan) {
	for i := range plans {
		if plans[i].Kind == "release" {
			continue
		}
		plans[i].Content += securityJob
		plans[i].Jobs = append(plans[i].Jobs, "security")
	}
}
