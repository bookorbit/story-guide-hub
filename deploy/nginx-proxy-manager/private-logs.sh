#!/bin/sh
# Read the proxy_host.conf template from the installed Nginx Proxy Manager version.
set -eu

awk '
  /^[[:space:]]*access_log \/data\/logs\/proxy-host-\{\{ id \}\}_access\.log proxy;[[:space:]]*$/ {
    access++
    print "{% if forward_host == \"guidehub\" %}"
    print "  access_log off;"
    print "  error_log /dev/null;"
    print "{% else %}"
    print
    next
  }
  /^[[:space:]]*error_log \/data\/logs\/proxy-host-\{\{ id \}\}_error\.log warn;[[:space:]]*$/ {
    errors++
    if (access != 1) {
      unexpected = 1
    }
    print
    print "{% endif %}"
    next
  }
  { print }
  END {
    if (access != 1 || errors != 1 || unexpected) {
      print "Unexpected proxy-host logging directives. Check the installed template." > "/dev/stderr"
      exit 1
    }
  }
' "$1"
