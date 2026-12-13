#!/usr/bin/env bash
# The detection of post-tool.sh (dotfiles task/hooks), copied verbatim, run on each case (the cmd and out of post-tool.json;
# in.json when present): bash record.sh writes post-tool.json again. The Go port must give the same.
mask() {
    perl -0777 -pe 'sub mk { my $s = shift; $s =~ tr/;&|(\n\x27"/\x1a-\x1f\x19/; $s }
        s{(<<-?[ \t]*([\x27"]?)(\w+)\2[^\n]*)(\n.*?\n[ \t]*\3[ \t]*)(?=\n|\z)}{$1 . mk($4)}gse;
        s{(\x27[^\x27]*\x27|"(?:[^"\\]|\\.)*")}{mk($1)}gse' <<<"$1" 2>/dev/null || printf '%s\n' "$1"
}
unmask() { tr '\032\033\034\035\036\037\031' ';&|(\n\047"'; }
[[ -f in.json ]] || jq '[.[] | {cmd, out}]' post-tool.json > in.json
n=$(jq length in.json)
for ((i = 0; i < n; i++)); do
    raw=$(jq -r ".[$i].cmd" in.json); out=$(jq -r ".[$i].out" in.json)
    cmd=$(mask "$raw")
    push=false pr="" test=false run=""
    if [[ $cmd =~ (^|[\;\&\|\(]|$'\n')[[:space:]]*git([[:space:]]+-C[[:space:]]+[^[:space:]]+)?[[:space:]]+push([[:space:]]|$) ]] &&
        ! [[ $cmd =~ push[^\;\&\|]*(--dry-run|[[:space:]]-n([[:space:]]|$)) ]] && ! grep -q 'Everything up-to-date' <<<"$out"; then push=true; fi
    if [[ $cmd =~ (^|[\;\&\|\(]|$'\n')[[:space:]]*gh[[:space:]]+pr[[:space:]]+create ]]; then
        pr=$(grep -oE 'https://[^[:space:]]+/pull/[0-9]+' <<<"$out" | tail -1)
    fi
    tool_re='((npm|pnpm|yarn|bun)([[:space:]]+run)?[[:space:]]+test|(python3?[[:space:]]+-m[[:space:]]+)?pytest|go[[:space:]]+test|cargo[[:space:]]+test|dotnet[[:space:]]+test|(bundle[[:space:]]+exec[[:space:]]+)?rspec|(npx[[:space:]]+)?(jest|vitest)|make[[:space:]]+(test|check)|(bash[[:space:]]+)?[^[:space:];&|]*(e2e|unit)\.sh)([[:space:]]|$)'
    test_re='(^|[;&|(]|'$'\n'')[[:space:]]*([A-Z_][A-Z0-9_]*=[^[:space:]]*[[:space:]]+)*'$tool_re
    if [[ $cmd =~ $test_re ]]; then
        fail_re='(^|[[:space:]])(FAIL|FAILED)([[:space:]:]|$)|(^|[^0-9])[1-9][0-9]* (failed|failing|failures?)|^not ok|--- FAIL|Failed: *[1-9]'
        if ! grep -qE "$fail_re" <<<"$out"; then
            test=true
            run=$(tr ';&|\n' '\n\n\n\n' <<<"$cmd" | TOOL_RE=$tool_re perl -ne 'if (/(?:^|\()[[:space:]]*((?:[A-Z_][A-Z0-9_]*=[^[:space:]]*[[:space:]]+)*$ENV{TOOL_RE}.*)/) { print "$1\n"; exit }' |
                unmask | sed -E 's/[[:space:]]+[0-9]*>+[^[:space:]]*//g; s/[[:space:])]+$//' | tr -s '[:space:]' ' ' | cut -c1-100)
            [[ -n $run ]] || run=$(head -1 <<<"$raw" | cut -c1-100)
        fi
    fi
    jq -nc --arg cmd "$raw" --arg out "$out" --argjson push $push --arg pr "$pr" --argjson test $test --arg run "$run" \
        '{cmd: $cmd, out: $out, push: $push, pr: $pr, test: $test, run: $run}'
done | jq -s . > post-tool.json
