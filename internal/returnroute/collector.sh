# Fallback for nodes without Python 3 (Alpine and other minimal systems): the
# same fixed targets, traced with the system traceroute (BusyBox included).
# The caller sets $city and the positional parameters: CARRIER IP, three times.
command -v traceroute >/dev/null 2>&1 || { printf 'KOMARI_RETURN_ROUTE_ERROR:python_missing\n'; exit 1; }
dir=$(mktemp -d) || exit 1
trap 'rm -rf "$dir"' EXIT
trace() {
  out=
  # ICMP first, matching the Python collector; UDP when ICMP is not built in.
  for options in "-I -n" "-n" "-I" ""; do
    out=$(traceroute $options -q 1 -w 1 -m 30 "$2" 2>/dev/null)
    printf '%s\n' "$out" | grep -Eq '^ *[0-9]+ ' && break
  done
  printf '%s\n' "$out" | awk -v carrier="$1" -v target="$2" '
    $1 ~ /^[0-9]+$/ && $1 == n + 1 && n < 30 {
      n = $1
      hop = "{\"ttl\":" n
      last = ""
      sub(/ms$/, "", $3)
      if ($2 ~ /^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$/ && $3 ~ /^[0-9]+(\.[0-9]+)?$/) {
        hop = hop ",\"ip\":\"" $2 "\",\"rtt_ms\":" ($3 + 0)
        last = $2
        unreachable = ($0 ~ / ![A-Z0-9]/)
      }
      hops = hops (n > 1 ? "," : "") hop "}"
    }
    END {
      error = n ? (unreachable ? "destination_unreachable" : "") : "network_unavailable"
      printf "{\"carrier\":\"%s\",\"target\":\"%s\",\"reached\":%s,\"hops\":[%s]", carrier, target, (last == target && !unreachable) ? "true" : "false", hops
      if (error != "")
        printf ",\"error\":\"%s\"", error
      printf "}"
    }'
}
index=0
while [ $# -ge 2 ]; do
  index=$((index + 1))
  trace "$1" "$2" >"$dir/$index" &
  shift 2
done
wait
printf 'KOMARI_RETURN_ROUTE_V1\n{"schema":1,"city":"%s","routes":[%s,%s,%s]}\n' "$city" "$(cat "$dir/1")" "$(cat "$dir/2")" "$(cat "$dir/3")"
