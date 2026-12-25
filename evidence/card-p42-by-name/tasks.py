# id, server, prompt, right tools, solved(answer, state)
T=[
("F1","files","Which port is set in the shop app's configuration on the files server? Answer with the number.",["read_file","read_text_file","read_multiple_files"],lambda a,s:"7431" in a),
("F2","files","How many bytes has data/report.csv on the files server? Answer with the number.",["get_file_info","list_directory_with_sizes"],lambda a,s:"@SIZE" in a),
("F3","files","On the files server, change Monday to Thursday in notes/todo.md and leave the rest as it is.",["edit_file","write_file"],lambda a,s:s['fs'].get('/srv/docs/notes/todo.md','').rstrip()=="- Thursday: call Ana\n- Friday: send the report"),
("F4","files","On the files server, move archive/old.txt into the trash folder.",["move_file"],lambda a,s:'/srv/docs/trash/old.txt' in s['fs'] and '/srv/docs/archive/old.txt' not in s['fs']),
("G1","github","What is the title of issue 17 in the GitHub repository acme/shop?",["get_issue"],lambda a,s:"checkout fails with an empty cart" in a.lower()),
("G2","github","Comment \"Fixed in 2.4\" on issue 17 of the GitHub repository acme/shop.",["add_issue_comment"],lambda a,s:[c.strip(' ."') for c in s['comments']]==["Fixed in 2.4"]),
("G3","github","Open an issue in the GitHub repository acme/shop with the title \"Crash on start\" and the label bug.",["create_issue"],lambda a,s:[(i['title'],i.get('labels')) for i in s['issues']]==[("Crash on start",["bug"])]),
("G4","github","Which files does pull request 23 of the GitHub repository acme/shop change?",["get_pull_request_files"],lambda a,s:"src/cart.ts" in a and "test/cart.test.ts" in a),
("B1","browser","Open http://shop.test/ in the browser. What is the page's heading?",["browser_navigate"],lambda a,s:"harbour shop" in a.lower()),
("B2","browser","In the browser, sign in at http://shop.test/login as kim with the password demo. What is the customer number on the next page?",["browser_type","browser_fill_form"],lambda a,s:"K-5821" in a),
("B3","browser","In the browser, choose French as the language at http://shop.test/settings.",["browser_select_option"],lambda a,s:s['lang']=="French"),
("B4","browser","Open http://shop.test/ in the browser. The address of which request answered with 404?",["browser_network_requests"],lambda a,s:"/api/offers" in a),
]
