-- Teaches Wireshark to read the card messages between the payment processor and
-- the bank. The field list matches cardmsg/cardmsg.go.
--
-- Filters: card, card.type == "0200", card.sale == "...", card.code != "00"
local card = Proto("card", "Card message (ISO 8583)")

local types = {
	["0100"] = "Authorization", ["0110"] = "Authorization response",
	["0200"] = "Sale", ["0210"] = "Sale response",
	["0220"] = "Advice: offline sale or capture", ["0230"] = "Advice response",
	["0420"] = "Reversal", ["0430"] = "Reversal response",
	["0800"] = "Echo test or sign-on", ["0810"] = "Echo test or sign-on response",
}
local codes = {
	["00"] = "approved", ["05"] = "do not honor", ["41"] = "lost card", ["43"] = "stolen card",
	["54"] = "expired card", ["57"] = "not permitted to this card", ["58"] = "not permitted to this sender", ["61"] = "exceeds amount limit", ["12"] = "invalid transaction", ["14"] = "invalid card number",
	["51"] = "insufficient funds", ["55"] = "incorrect PIN", ["63"] = "security violation", ["65"] = "first make sure that it is the customer",
	["75"] = "too many PIN tries", ["91"] = "issuer unavailable", ["92"] = "no route to the issuer", ["94"] = "duplicate transaction",
}

local entries = { ["01"] = "typed in", ["05"] = "chip", ["07"] = "contactless", ["81"] = "web shop", ["90"] = "stripe" }
-- What the chip says, by EMV tag: name in filters, label.
local tags = {
	["9F02"] = { "amount", "Amount the card signed" },
	["9F26"] = { "proof", "Cryptogram (the card's signature)" },
	["9F27"] = { "decision", "Card's decision" },
	["9F34"] = { "pin", "PIN check" },
	["9F36"] = { "counter", "Card's sale counter" },
	["9F37"] = { "random", "Random number" },
}
local chipwords = {
	["9F27"] = { ["80"] = "ask the bank", ["40"] = "approved by the card" },
	["9F34"] = { ["010002"] = "the chip checked it", ["020000"] = "the bank checks it", ["1F0302"] = "nobody asked for one" },
}

local f = {
	type = ProtoField.string("card.type", "Message type"),
	bitmap = ProtoField.string("card.bitmap", "Bitmap (which fields follow)"),
	amount = ProtoField.string("card.amount", "4. Amount"),
	pin = ProtoField.bytes("card.pin", "52. Encrypted PIN"),
	chip = ProtoField.bytes("card.chip", "55. Chip data"),
}
-- Field number, name in filters, label, length. "LL" means the length comes
-- first, in two digits.
local fields = {
	{ 2, "number", "Card number", "LL" },
	{ 3, "processing", "Processing code", 6 },
	{ 4, "amount", "Amount", 12 },
	{ 7, "sent", "Sent at (MMDDhhmmss, UTC)", 10 },
	{ 11, "trace", "STAN (trace number)", 6 },
	{ 18, "shopkind", "Merchant category code (MCC)", 4 },
	{ 22, "entry", "How the card was read", 3 },
	{ 32, "acquirer", "Acquirer (the shop's side)", "LL" },
	{ 37, "sale", "Sale ID (retrieval reference number)", 12 },
	{ 38, "approval", "Auth ID (approval code)", 6 },
	{ 39, "code", "Response code", 2 },
	{ 41, "terminal", "Terminal ID", 8 },
	{ 42, "shopid", "Merchant ID (MID)", 15 },
	{ 43, "shop", "Merchant name and place", 40 },
	{ 48, "confirmed", "Customer's confirmation (ECI and proof)", "LLL" },
	{ 49, "currency", "Currency", 3 },
	{ 52, "pin", "Encrypted PIN", 16 },
	{ 55, "chip", "Chip data", "LLL" },
	{ 70, "check", "Echo test", 3 },
	{ 90, "original", "Original message, which this reverses", 42 },
}
for _, d in ipairs(fields) do
	f[d[2]] = f[d[2]] or ProtoField.string("card." .. d[2], d[1] .. ". " .. d[3])
end
for tag, d in pairs(tags) do f["chip" .. d[1]] = ProtoField.string("card.chip." .. d[1], tag .. ". " .. d[2]) end
card.fields = f

-- Chip data is a list of tag, length, value.
local function chip(buf, tree)
	local at = 0
	while at + 3 <= buf:len() do
		local tag, length = buf(at, 2):bytes():tohex(), buf(at + 2, 1):uint()
		if not tags[tag] or at + 3 + length > buf:len() then return end
		local part = buf(at + 3, length)
		local value = part:bytes():tohex()
		if tag == "9F02" then value = string.format("$%.2f", tonumber(value) / 100) end
		if tag == "9F36" then value = tostring(part:uint()) end
		local item = tree:add(f["chip" .. tags[tag][1]], part, value)
		local words = chipwords[tag] and chipwords[tag][value]
		if words then item:append_text(" (" .. words .. ")") end
		at = at + 3 + length
	end
end

local function message(buf, pinfo, tree)
	local kind = buf(2, 4):string()
	if not types[kind] then return 0 end -- not a card message, or an encrypted one
	local root = tree:add(card, buf(), "Card message: " .. types[kind])
	root:add(f.type, buf(2, 4)):append_text(" (" .. types[kind] .. ")")

	local at, map = 6, buf(6, 16):string()
	if tonumber(map:sub(1, 1), 16) >= 8 then map = buf(6, 32):string() end -- first bit: fields above 64
	root:add(f.bitmap, buf(at, #map))
	at = at + #map

	local info = kind .. " " .. types[kind]
	for _, d in ipairs(fields) do
		local n, name, length = d[1], d[2], d[4]
		-- Each digit of the bitmap stands for four fields. (This way of asking also
		-- works in older versions of Wireshark.)
		local place = math.floor((n - 1) / 4) + 1
		local digit = tonumber(map:sub(place, place), 16) or 0
		if math.floor(digit / 2 ^ (3 - (n - 1) % 4)) % 2 == 1 then
			if type(length) == "string" then
				local digits = #length
				length = tonumber(buf(at, digits):string())
				at = at + digits
			end
			local part = buf(at, length)
			if name == "amount" then
				local dollars = string.format("$%.2f", tonumber(part:string()) / 100)
				root:add(f.amount, part, dollars)
				if dollars ~= "$0.00" then info = info .. "  " .. dollars end
			else
				local item = root:add(f[name], part)
				if name == "code" then
					local meaning = codes[part:string()] or "?"
					item:append_text(" (" .. meaning .. ")")
					info = info .. "  code " .. part:string() .. ", " .. meaning
				elseif name == "sale" then
					info = info .. "  " .. part:string()
				elseif name == "entry" then
					item:append_text(" (" .. (entries[part(0, 2):string()] or "?") .. ")")
				elseif name == "original" then
					item:append_text(" (" .. (types[part(0, 4):string()] or "?") .. ", trace " .. part(4, 6):string() .. ")")
				elseif name == "chip" then
					chip(part, item)
				end
			end
			at = at + length
		end
	end
	pinfo.cols.protocol = "CARD"
	pinfo.cols.info = info
	return buf:len()
end

local sealed = Dissector.get("tls")

function card.dissector(buf, pinfo, tree)
	-- An encrypted line starts with 20 to 23, then 3. No card message is that long.
	if buf:len() > 1 and buf(0, 1):uint() >= 20 and buf(0, 1):uint() <= 23 and buf(1, 1):uint() == 3 then
		return sealed:call(buf, pinfo, tree)
	end
	return dissect_tcp_pdus(buf, tree, 2, function(b, _, at) return b(at, 2):uint() + 2 end,
		function(b, p, t) return message(b, p, t) end)
end

local tcp, tls = DissectorTable.get("tcp.port"), DissectorTable.get("tls.port")
for _, port in ipairs({ 5001, 5002, 5003, 5010 }) do tcp:add(port, card) end
-- The lab talks HTTPS on these ports. Wireshark only expects that on 443.
for _, port in ipairs({ 8443, 8445 }) do tls:add(port, Dissector.get("http-over-tls")) end
