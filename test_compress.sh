#!/bin/bash
set -e

cd ~/tokensaver

# Start server in background
./tokensaver serve &
SERVER_PID=$!
sleep 1

# Test 1: Initialize and list tools
echo "=== Test 1: Initialize and list tools ==="
cat > /tmp/test_req.json <<'EOF'
{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","clientId":"test","capabilities":{}}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"tools/list"}
EOF
cat /tmp/test_req.json | ./tokensaver serve 2>/dev/null

# Test 2: Compress a large JSON payload
echo ""
echo "=== Test 2: Compress large JSON ==="
cat > /tmp/test_req2.json <<'EOF'
{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","clientId":"test","capabilities":{}}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"tokensaver_compress","arguments":{"input":"{\"data\": [\"item1\", \"item2\", \"item3\", \"item4\", \"item5\", \"item6\", \"item7\", \"item8\", \"item9\", \"item10\", \"item11\", \"item12\", \"item13\", \"item14\", \"item15\", \"item16\", \"item17\", \"item18\", \"item19\", \"item20\"], \"metadata\": {\"created\": \"2026-12-13T17:43:00Z\", \"version\": \"1.0\", \"source\": \"test\", \"tags\": [\"tag1\", \"tag2\", \"tag3\", \"tag4\", \"tag5\"]}}"}}}
EOF
cat /tmp/test_req2.json | ./tokensaver serve 2>/dev/null

# Test 3: Test retrieve
echo ""
echo "=== Test 3: Retrieve (need handle from Test 2) ==="

kill $SERVER_PID 2>/dev/null
wait $SERVER_PID 2>/dev/null