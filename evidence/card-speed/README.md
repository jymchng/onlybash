# What the merges from 0.8.150 to 0.8.176 cost

Release builds (Go 1.26.12), a stand-in model on the same machine, throwaway
homes, a project of 3,000 files, `bypassPermissions`. Six rounds with the three versions in turn;
medians [quartiles]. The host took 50 to 85% of this machine's processor time
and stopped it for up to 100 ms at a time, so clock times and requests per
second prove little here; CPU time and memory do.

```text
                                                                    dev                      150                      176
version cpu ms                                      3.843 [3.487-4.148]      4.466 [3.717-5.139]      3.416 [2.635-4.788]
screen cold ms                                          415.6 [375-476]            492 [316-568]        364 [306.4-515.7]
screen warm ms                                            196 [124-284]          202 [179.7-236]        187.8 [121.4-280]
idle daemon rss MB                                  24.24 [24.12-24.32]      19.07 [18.94-19.19]      20.48 [20.42-20.54]
idle daemon private MB                              5.748 [5.637-5.832]      5.447 [5.355-5.504]      5.609 [5.562-5.652]
loop plain call to next request ms                      67.1 [40-85.88]            20 [20-66.35]            49.24 [20-72]
loop plain tool end to next request ms                2.013 [0.9489-16]              0 [0-1.216]          1.922 [0-5.342]
loop plain daemon cpu ms/call                            4.5 [3.75-5.5]             4 [3.5-4.25]           5.25 [3.5-5.5]
loop hooks call to next request ms                          88 [88-112]        95.78 [88.17-100]              96 [88-104]
loop hooks tool end to next request ms                     12.39 [0-20]           15.98 [9.9-20]         10.78 [6.235-20]
loop hooks daemon cpu ms/call                             5.875 [5-7.5]          6.75 [5.5-8.25]          7.25 [6.75-8.5]
turns per s (8 side by side)                        4.928 [4.445-5.969]      2.111 [1.616-2.639]      5.668 [4.211-7.255]
turn daemon cpu ms                                  16.41 [16.15-17.29]      29.64 [26.46-30.31]       17.6 [16.88-17.81]
after 96 sessions rss MB                            31.97 [31.52-32.37]      27.14 [27.11-27.19]         27.38 [27-28.05]
after 96 sessions private MB                        11.75 [11.43-12.08]      12.82 [12.66-12.87]       10.84 [10.53-11.5]
per open stream private KB                             15.34 [13.28-18]       17.52 [16.12-17.8]      16.76 [15.08-18.36]
100 idle streams daemon cpu ms/s                        3.333 [0-3.333]          1.667 [0-6.667]          1.667 [0-6.667]
http health c001 req/s                                 2154 [1935-2728]         2256 [1738-2940]         1876 [1312-2091]
http health c001 p99 ms                              2.773 [1.58-5.472]        2.18 [0.798-14.8]     5.344 [0.9463-14.12]
http health c001 cpu us/req                         40.94 [25.84-71.99]      30.38 [26.49-34.43]      36.24 [31.82-38.09]
http health c032 req/s                                 2104 [1737-3109]         2961 [1999-3411]         1802 [1379-2509]
http health c032 p99 ms                                 102 [97.21-172]      99.83 [94.76-160.7]          176.3 [140-184]
http health c032 cpu us/req                         28.69 [24.79-37.84]      28.27 [25.63-33.75]      33.08 [29.21-55.49]
http health c256 req/s                                 2654 [2317-3706]         3455 [2161-4327]         1920 [1816-2890]
http health c256 p99 ms                                   389 [312-404]          304 [197-393.3]        388.7 [383.9-588]
http health c256 cpu us/req                         32.66 [28.45-40.76]      41.61 [29.39-45.78]       58.02 [43.23-67.2]
http session c001 req/s                                2301 [2046-2448]        3046 [826.6-3395]         1836 [1315-2159]
http session c001 p99 ms                               0.2553 [0-10.86]         4.925 [2.065-20]          13.24 [4.55-16]
http session c001 cpu us/req                        27.11 [26.67-40.73]      29.84 [24.33-47.26]      30.51 [25.27-34.05]
http session c032 req/s                                2514 [2195-3114]         2726 [1851-3146]         2614 [1492-3548]
http session c032 p99 ms                                  104 [100-104]      113.1 [104.9-176.5]             102 [88-168]
http session c032 cpu us/req                        28.67 [24.08-30.45]      30.18 [28.98-31.28]      34.54 [30.78-48.43]
http session c256 req/s                                3542 [2269-4135]         3160 [1854-4161]         2549 [2104-3074]
http session c256 p99 ms                              260.7 [198.9-304]            284 [216-300]            352 [216-436]
http session c256 cpu us/req                        36.58 [33.79-50.92]      31.27 [29.62-35.86]       34.8 [31.93-37.61]
http sessions c001 req/s                            466.6 [442.9-508.5]      399.7 [361.5-433.7]        428.1 [387-467.7]
http sessions c001 p99 ms                                    86 [84-92]          85.38 [74.5-88]            84 [83.48-92]
http sessions c001 cpu us/req                       191.2 [162.6-243.5]      216.1 [186.2-295.6]      187.5 [153.1-265.5]
http sessions c032 req/s                              618 [495.3-804.7]      523.5 [437.4-678.8]          672.8 [574-729]
http sessions c032 p99 ms                               242.7 [192-296]          205.7 [192-276]            204 [188-220]
http sessions c032 cpu us/req                         142.8 [130.3-150]      196.3 [176.7-214.3]      146.3 [138.4-150.3]
http sessions c256 req/s                             928.9 [895.2-1002]        744 [579.1-895.3]        841 [723.2-957.4]
http sessions c256 p99 ms                             645.6 [601.3-700]       992.4 [888.3-1188]          758 [573-803.1]
http sessions c256 cpu us/req                       188.9 [152.6-281.6]        198 [183.2-208.3]          164 [153-208.7]
http tasks c001 req/s                                  1766 [1494-2179]         1974 [1650-2330]        1392 [962.4-1767]
http tasks c001 p99 ms                                 9.147 [2.877-16]     3.785 [0.8907-5.578]             14.29 [0-20]
http tasks c001 cpu us/req                          41.23 [35.61-47.14]       46.06 [37.22-57.2]       52.03 [35.9-65.82]
http tasks c032 req/s                                  2027 [1765-2494]         1869 [1688-1922]         1822 [1323-2435]
http tasks c032 p99 ms                                    107 [104-192]            124 [112-192]            148 [108-192]
http tasks c032 cpu us/req                          41.95 [38.64-44.25]       52.54 [39.1-68.65]       47.06 [38.1-83.48]
http tasks c256 req/s                                  2456 [2152-2609]         2249 [1922-3628]         2258 [2114-2728]
http tasks c256 p99 ms                                  348 [285.1-408]            302 [200-392]        339.8 [302.6-392]
http tasks c256 cpu us/req                          46.39 [42.54-47.93]      40.63 [38.57-41.64]         58.64 [55.02-66]
http events c001 req/s                                481.7 [417-661.4]         1649 [1523-1789]      473.6 [462.7-554.5]
http events c001 p99 ms                                      86 [76-88]         19.58 [9.897-20]               88 [84-88]
http events c001 cpu us/req                         185.7 [161.9-219.1]      58.26 [49.23-71.29]        209 [141.9-233.3]
http events c032 req/s                              626.3 [576.9-749.2]         1859 [1653-2053]      609.2 [495.3-763.9]
http events c032 p99 ms                                   206 [192-212]            176 [120-196]        203.1 [196-207.1]
http events c032 cpu us/req                         171.5 [144.9-183.6]      56.82 [48.54-60.49]      158.9 [149.7-176.4]
http events c256 req/s                               814.9 [785.5-1007]         2216 [1885-2690]      810.7 [691.1-991.4]
http events c256 p99 ms                                 1104 [680-1288]        303.9 [278-384.9]        1010 [730.4-1195]
http events c256 cpu us/req                         175.7 [166.7-208.2]       62.98 [55.78-70.1]      159.4 [155.1-172.9]
after load private MB                               33.92 [33.48-35.24]         26 [24.32-26.29]      29.71 [26.84-32.27]
```

- Worse: only the events of a finished turn, which were read from the whole
  session log each time. #501 and #506 mend that; the numbers are there.
- 5 MB more resident memory of an idle daemon are pages of the larger program
  file; its own memory grew by 0.3 MB.
- Better: a short turn costs the daemon about half the CPU time.

Allocations of the benchmarks that both versions have (api, runtime, store,
tui) are equal within a few, but for a redraw of the terminal: 10 KB more each.

## After /stop

`onlybash schedule list` of a conversation with a `/loop` that sets its own pace
and an hourly reminder, the real program in tmux:

1. `01-while-the-conversation-is-open`: both are active.
2. `02-after-stop`: the loop is over; the reminder waits until the conversation
   is opened again.
3. `03-after-stop-60-columns`.
