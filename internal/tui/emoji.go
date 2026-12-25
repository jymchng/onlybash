package tui

// Emoji by their short names: ":heart:" becomes the emoji as its last colon is
// typed, and a colon with two letters opens the menu of the names.

import (
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// emojiNames has the common names, each before its emoji.
const emojiNames = `smile 😄 smiley 😃 grin 😁 grinning 😀 laughing 😆 joy 😂 rofl 🤣 slightly_smiling_face 🙂 upside_down_face 🙃 wink 😉 blush 😊
innocent 😇 heart_eyes 😍 star_struck 🤩 kissing_heart 😘 yum 😋 stuck_out_tongue 😛 zany_face 🤪 hugs 🤗 thinking 🤔 shushing_face 🤫
zipper_mouth_face 🤐 raised_eyebrow 🤨 neutral_face 😐 expressionless 😑 smirk 😏 unamused 😒 roll_eyes 🙄 grimacing 😬
relieved 😌 pensive 😔 sleepy 😪 sleeping 😴 mask 😷 dizzy_face 😵 exploding_head 🤯 partying_face 🥳 sunglasses 😎 nerd_face 🤓
monocle_face 🧐 confused 😕 worried 😟 open_mouth 😮 astonished 😲 flushed 😳 pleading_face 🥺 fearful 😨 cold_sweat 😰
cry 😢 sob 😭 scream 😱 disappointed 😞 sweat 😓 sweat_smile 😅 weary 😩 tired_face 😫 yawning_face 🥱 triumph 😤 rage 😡
angry 😠 skull 💀 poop 💩 clown_face 🤡 ghost 👻 alien 👽 robot 🤖 see_no_evil 🙈 heart ❤️ orange_heart 🧡 yellow_heart 💛
green_heart 💚 blue_heart 💙 purple_heart 💜 black_heart 🖤 white_heart 🤍 broken_heart 💔 sparkling_heart 💖 100 💯 boom 💥
dizzy 💫 sweat_drops 💦 dash 💨 speech_balloon 💬 thought_balloon 💭 zzz 💤 wave 👋 raised_hand ✋ vulcan_salute 🖖 ok_hand 👌
v ✌️ crossed_fingers 🤞 metal 🤘 call_me_hand 🤙 point_left 👈 point_right 👉 point_up ☝️ point_down 👇 +1 👍 thumbsup 👍
-1 👎 thumbsdown 👎 fist ✊ facepunch 👊 clap 👏 raised_hands 🙌 open_hands 👐 handshake 🤝 pray 🙏 writing_hand ✍️ muscle 💪
brain 🧠 eyes 👀 facepalm 🤦 shrug 🤷 dog 🐶 cat 🐱 fox_face 🦊 bear 🐻 panda_face 🐼 lion 🦁 tiger 🐯 unicorn 🦄 cow 🐮 pig 🐷
monkey 🐒 chicken 🐔 penguin 🐧 bird 🐦 owl 🦉 frog 🐸 turtle 🐢 snake 🐍 whale 🐳 dolphin 🐬 octopus 🐙 crab 🦀 snail 🐌 butterfly 🦋
bug 🐛 ant 🐜 bee 🐝 hamster 🐹 seedling 🌱 evergreen_tree 🌲 cactus 🌵 four_leaf_clover 🍀 mushroom 🍄 rose 🌹 sunflower 🌻
apple 🍎 banana 🍌 lemon 🍋 strawberry 🍓 avocado 🥑 pizza 🍕 hamburger 🍔 taco 🌮 popcorn 🍿 cake 🍰 birthday 🎂 cookie 🍪
doughnut 🍩 coffee ☕ tea 🍵 beer 🍺 beers 🍻 wine_glass 🍷 champagne 🍾 earth_americas 🌎 earth_africa 🌍 earth_asia 🌏
globe_with_meridians 🌐 sunny ☀️ cloud ☁️ rainbow 🌈 umbrella ☔ snowflake ❄️ snowman ⛄ zap ⚡ fire 🔥 droplet 💧 ocean 🌊
star ⭐ star2 🌟 sparkles ✨ moon 🌔 sun_with_face 🌞 tada 🎉 confetti_ball 🎊 balloon 🎈 gift 🎁 christmas_tree 🎄 jack_o_lantern 🎃
trophy 🏆 medal_sports 🏅 1st_place_medal 🥇 soccer ⚽ basketball 🏀 dart 🎯 video_game 🎮 game_die 🎲 art 🎨 musical_note 🎵
headphones 🎧 guitar 🎸 rocket 🚀 airplane ✈️ car 🚗 bike 🚲 ship 🚢 anchor ⚓ construction 🚧 rotating_light 🚨 house 🏠
office 🏢 hourglass ⌛ watch ⌚ alarm_clock ⏰ stopwatch ⏱️ calendar 📅 iphone 📱 computer 💻 keyboard ⌨️ desktop_computer 🖥️
printer 🖨️ floppy_disk 💾 cd 💿 camera 📷 tv 📺 battery 🔋 electric_plug 🔌 bulb 💡 flashlight 🔦 book 📖 books 📚 notebook 📓
memo 📝 pencil2 ✏️ page_facing_up 📄 clipboard 📋 bar_chart 📊 chart_with_upwards_trend 📈 chart_with_downwards_trend 📉
pushpin 📌 paperclip 📎 link 🔗 scissors ✂️ file_folder 📁 open_file_folder 📂 wastebasket 🗑️ package 📦 email 📧 envelope ✉️
inbox_tray 📥 outbox_tray 📤 mailbox 📫 mag 🔍 lock 🔒 unlock 🔓 key 🔑 hammer 🔨 wrench 🔧 hammer_and_wrench 🛠️ gear ⚙️
nut_and_bolt 🔩 toolbox 🧰 magnet 🧲 microscope 🔬 telescope 🔭 test_tube 🧪 dna 🧬 pill 💊 broom 🧹 bell 🔔 no_bell 🔕 loudspeaker 📢
mega 📣 moneybag 💰 dollar 💵 credit_card 💳 gem 💎 crown 👑 shield 🛡️ bomb 💣 crystal_ball 🔮 flag_white 🏳️ checkered_flag 🏁
triangular_flag_on_post 🚩 white_check_mark ✅ heavy_check_mark ✔️ ballot_box_with_check ☑️ x ❌ negative_squared_cross_mark ❎
heavy_plus_sign ➕ heavy_minus_sign ➖ question ❓ exclamation ❗ bangbang ‼️ warning ⚠️ no_entry ⛔ no_entry_sign 🚫
stop_sign 🛑 recycle ♻️ arrow_up ⬆️ arrow_down ⬇️ arrow_left ⬅️ arrow_right ➡️ arrows_counterclockwise 🔄 leftwards_arrow_with_hook ↩️
information_source ℹ️ infinity ♾️ copyright ©️ tm ™️ red_circle 🔴 orange_circle 🟠 yellow_circle 🟡 green_circle 🟢
large_blue_circle 🔵 purple_circle 🟣 black_circle ⚫ white_circle ⚪`

// emojiToken is the name being typed at the end of the input, with its colon.
func emojiToken(input string) (string, bool) {
	token := input[strings.LastIndexAny(input, " \n\t")+1:]
	name, ok := strings.CutPrefix(token, ":")
	if !ok || len(name) < 2 || strings.Trim(name, "abcdefghijklmnopqrstuvwxyz0123456789_+-") != "" {
		return "", false
	}
	return token, true
}

func (m *model) emojiOff() bool {
	return m.shellMode || turnedOff(m.opts.screen().EmojiCompletionEnabled)
}

// emojiTargets are the emoji whose name has token in it, those that begin
// with it first.
func (m *model) emojiTargets(token string) (first []mention) {
	if m.emojiOff() {
		return nil
	}
	var rest []mention
	words := strings.Fields(emojiNames)
	for i := 0; i < len(words); i += 2 {
		row := mention{Token: words[i+1], Description: ":" + words[i] + ":", Kind: "emoji"}
		switch at := strings.Index(words[i], token[1:]); {
		case at == 0 && len(first) > 0 && len(row.Description) < len(first[0].Description):
			first = slices.Insert(first, 0, row) // the shortest is the nearest
		case at == 0:
			first = append(first, row)
		case at > 0:
			rest = append(rest, row)
		}
	}
	return append(first, rest...)
}

// typedEmoji replaces ":name:" before the caret when its last colon was typed.
func (m *model) typedEmoji(msg tea.KeyMsg) {
	if msg.Type != tea.KeyRunes || msg.Paste || len(msg.Runes) == 0 || msg.Runes[len(msg.Runes)-1] != ':' || m.emojiOff() {
		return
	}
	all := []rune(m.input.Value())
	at := min(m.input.Position(), len(all))
	before, ok := strings.CutSuffix(string(all[:at]), ":")
	if !ok {
		return
	}
	token := before[strings.LastIndexAny(before, " \n\t")+1:]
	words := strings.Fields(emojiNames)
	for i := 0; i < len(words); i += 2 {
		if token == ":"+words[i] {
			before = strings.TrimSuffix(before, token) + words[i+1]
			m.input.SetValue(before + string(all[at:]))
			m.input.SetCursor(len([]rune(before)))
			m.syncMenus()
			return
		}
	}
}
