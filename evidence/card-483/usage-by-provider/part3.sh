conf <<J
{"provider":"one","modelPricing":{},"providers":{"one":{"api":"openai","auth":"none","baseUrl":"http://127.0.0.1:$P/v1","model":"standin-1"},"two":{"api":"openai","auth":"none","baseUrl":"http://localhost:$P/v1","model":"standin-1"}}}
J
echo 12000 > $D/tokens; serve; start
say "hello"; sleep 4
say "/model"; sleep 3; see 01-the-other-provider; t send-keys Down; sleep 1; t send-keys C-s; sleep 2; say "hello again"; sleep 4
say "/usage"; sleep 3; see 02-usage
