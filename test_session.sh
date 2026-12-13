#!/bin/bash
set -e

cd ~/tokensaver

# Clean up old CCR db
rm -f ~/.tokensaver/ccr.db

# Build all requests into one file
cat > /tmp/all_requests.json <<'EOF'
{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","clientId":"test","capabilities":{}}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"tools/list"}
{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"tokensaver_compress","arguments":{"input":"{\"users\": [{\"id\": 1, \"name\": \"Alice\", \"email\": \"alice@example.com\", \"roles\": [\"admin\", \"user\"], \"metadata\": {\"created\": \"2026-01-01\", \"last_login\": \"2026-12-13\"}}, {\"id\": 2, \"name\": \"Bob\", \"email\": \"bob@example.com\", \"roles\": [\"user\"], \"metadata\": {\"created\": \"2026-01-02\", \"last_login\": \"2026-12-12\"}}, {\"id\": 3, \"name\": \"Charlie\", \"email\": \"charlie@example.com\", \"roles\": [\"user\", \"editor\"], \"metadata\": {\"created\": \"2026-01-03\", \"last_login\": \"2026-12-11\"}}, {\"id\": 4, \"name\": \"Diana\", \"email\": \"diana@example.com\", \"roles\": [\"admin\"], \"metadata\": {\"created\": \"2026-01-04\", \"last_login\": \"2026-12-10\"}}, {\"id\": 5, \"name\": \"Eve\", \"email\": \"eve@example.com\", \"roles\": [\"user\"], \"metadata\": {\"created\": \"2026-01-05\", \"last_login\": \"2026-12-09\"}}, {\"id\": 6, \"name\": \"Frank\", \"email\": \"frank@example.com\", \"roles\": [\"editor\"], \"metadata\": {\"created\": \"2026-01-06\", \"last_login\": \"2026-12-08\"}}, {\"id\": 7, \"name\": \"Grace\", \"email\": \"grace@example.com\", \"roles\": [\"user\", \"viewer\"], \"metadata\": {\"created\": \"2026-01-07\", \"last_login\": \"2026-12-07\"}}, {\"id\": 8, \"name\": \"Henry\", \"email\": \"henry@example.com\", \"roles\": [\"admin\", \"editor\"], \"metadata\": {\"created\": \"2026-01-08\", \"last_login\": \"2026-12-06\"}}, {\"id\": 9, \"name\": \"Iris\", \"email\": \"iris@example.com\", \"roles\": [\"user\"], \"metadata\": {\"created\": \"2026-01-09\", \"last_login\": \"2026-12-05\"}}, {\"id\": 10, \"name\": \"Jack\", \"email\": \"jack@example.com\", \"roles\": [\"viewer\"], \"metadata\": {\"created\": \"2026-01-10\", \"last_login\": \"2026-12-04\"}}], \"metadata\": {\"total\": 10, \"page\": 1, \"per_page\": 10, \"timestamp\": \"2026-12-13T18:00:00Z\", \"source\": \"api\", \"version\": \"2.1.0\"}}"}}}
{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"tokensaver_stats","arguments":{"scope":"store"}}}
EOF

# Run all in one server session
cat /tmp/all_requests.json | ./tokensaver serve 2>&1