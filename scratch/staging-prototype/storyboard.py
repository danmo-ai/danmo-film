#!/usr/bin/env python3
"""Standalone storyboard-draft prototype. Calls DeepSeek directly. No server code."""
import json, os, re, sys, time, threading, urllib.request, concurrent.futures
from pathlib import Path

RATE = 4.5
LINE_GAP = 0.2
ACTION_SEC = 2.5
MAX_SEG = float(os.environ.get("PROTO_MAX_SEG", "15"))
SPLIT_SEC = 90.0
MODEL = "deepseek-flash"
URL = "https://api.deepseek.com/chat/completions"
PRICE = {"miss": 1.0, "hit": 0.02, "out": 4.0}  # CNY per 1M tokens

LABELS = {"时间", "地点", "人物", "场景", "内景", "外景", "备注", "说明", "道具", "服装", "镜头", "画面", "字幕", "音效", "配乐", "BGM", "特写", "插入", "闪回", "转场", "标题", "片名"}
VERBS = ("说", "问", "喊", "说道", "问道", "喊道", "笑道", "叫道", "低声道")
CAM = [
    ("特写", ("特写",)),
    ("插入镜头", ("插入镜头", "插入：", "【插入")),
    ("推镜", ("推镜", "镜头推", "缓推", "【推近", "（推近")),
    ("拉镜", ("拉镜", "镜头拉", "拉远镜头", "【拉远", "（拉远")),
    ("摇镜", ("摇镜", "镜头摇")),
    ("跟拍", ("跟拍", "跟镜", "镜头跟")),
    ("俯拍", ("俯拍", "俯视镜头")),
    ("仰拍", ("仰拍", "仰视镜头")),
]


def key():
    return (os.environ.get("DANMO_EVAL_API_KEY") or os.environ.get("DEEPSEEK_API_KEY") or "").strip()


def is_heading(line):
    line = line.strip()
    upper = line.upper()
    if upper.startswith(("INT.", "EXT.", "INT ", "EXT ")) or line.startswith(("内景", "外景")):
        return True
    if not line.startswith("第"):
        return False
    rest = line[1:].lstrip()
    i = 0
    digits = "0123456789０１２３４５６７８９零一二三四五六七八九十百两 "
    while i < len(rest) and rest[i] in digits:
        i += 1
    if i == 0 or i >= len(rest) or rest[i] != "场":
        return False
    tail = rest[i + 1 :]
    return (not tail) or (not tail[0].isalnum()) or tail[0] in "日夜晨昏清傍黄内外景"


def parse_speech(line):
    line = line.strip()
    m = re.search(r"[：:]", line)
    if not m:
        return None
    head = line[: m.start()].strip()
    note = ""
    if "（" in head or "(" in head:
        cut = min([head.find(c) for c in "（(" if c in head])
        note, head = head[cut:], head[:cut].strip()
    name = head
    marks = note.upper()
    for suffix in ("O.S.", "V.O.", "OS", "VO"):
        if name.upper().endswith(suffix) and len(name) > len(suffix):
            marks += suffix
            name = name[: -len(suffix)].strip()
            break
    if (not name or len(name) > 8 or re.search(r"[。，,！？!?、\"“”△【】写着]", name)
            or name in LABELS or name.endswith(VERBS)):
        return None
    text = line[m.end() :].strip()
    while text[:1] in "（(":
        close = text.find("）") if text[0] == "（" else text.find(")")
        if close < 0:
            return None
        marks += text[1:close].upper()
        text = text[close + 1 :].strip()
    text = text.strip("\"“”「」").strip()
    if not text:
        return None
    return {"speaker": name, "text": text, "off": any(w in marks for w in ("OS", "O.S", "画外", "电话"))}


def spoken_units(text):
    units, in_word = 0.0, False
    for ch in text:
        if ch.isascii() and ch.isalnum():
            if not in_word:
                units += 1.5
                in_word = True
            continue
        in_word = False
        if ch.isalnum():
            units += 1.0
    return units


def sentences(line):
    return len([p for p in re.split(r"[。！？!?；;]", line) if re.search(r"[\w\u4e00-\u9fff]", p)])


def camera_dirs(line, speech):
    scanned = line
    if speech:
        scanned = line.replace(speech["text"], "", 1)
    found = []
    for label, words in CAM:
        if any(w in scanned for w in words):
            found.append(label)
    if "闪回" in scanned and "闪回结束" not in scanned and "结束闪回" not in scanned:
        found.append("闪回")
    return found


def parse_script(path):
    raw = Path(path).read_text().splitlines()
    scenes, cur = [], None
    for i, line in enumerate(raw, 1):
        if is_heading(line):
            cur = {"scene": f"S{len(scenes)+1:03d}", "heading": line.strip(), "start": i, "end": i, "lines": []}
            scenes.append(cur)
            continue
        if cur is None:
            continue
        cur["end"] = i
        text = line.strip()
        if not text:
            continue
        speech = parse_speech(text)
        item = {"n": i, "text": text, "kind": "dialogue" if speech else "action"}
        if speech:
            item["speaker"] = speech["speaker"]
            item["said"] = speech["text"]
            item["off"] = speech["off"]
            item["sec"] = round(spoken_units(speech["text"]) / RATE + LINE_GAP, 2)
        else:
            item["sec"] = round(max(sentences(text), 1) * ACTION_SEC, 2)
        dirs = camera_dirs(text, speech)
        if dirs:
            item["camera"] = dirs
        cur["lines"].append(item)
    for sc in scenes:
        d = 0
        for item in sc["lines"]:
            if item["kind"] == "dialogue":
                d += 1
                item["id"] = f"{sc['scene']}_D{d:02d}"
        sc["est"] = round(sum(x["sec"] for x in sc["lines"]), 1)
    return scenes


def chunks(scene):
    if scene["est"] <= SPLIT_SEC or len(scene["lines"]) < 8:
        return [scene["lines"]]
    out, buf, acc = [], [], 0.0
    for item in scene["lines"]:
        if buf and acc + item["sec"] > SPLIT_SEC:
            out.append(buf)
            buf, acc = [], 0.0
        buf.append(item)
        acc += item["sec"]
    if buf:
        out.append(buf)
    return out


class Meter:
    def __init__(self):
        self.calls = []
        self.spent = 0.0
        self.lock = threading.Lock()

    def add(self, usage, seconds, tag):
        prompt = usage.get("prompt_tokens") or 0
        cached = (usage.get("prompt_cache_hit_tokens")
                  or (usage.get("prompt_tokens_details") or {}).get("cached_tokens")
                  or 0)
        out = usage.get("completion_tokens") or 0
        miss = max(prompt - cached, 0)
        cny = miss * PRICE["miss"] / 1e6 + cached * PRICE["hit"] / 1e6 + out * PRICE["out"] / 1e6
        with self.lock:
            self.spent += cny
            self.calls.append({"tag": tag, "input": prompt, "cached": cached, "output": out, "sec": round(seconds, 2), "cny": round(cny, 5)})
            spent = self.spent
        if spent > 30:
            raise SystemExit(f"spend {spent:.2f} CNY exceeded 30")


def chat(meter, tag, system, user, timeout=180):
    body = json.dumps({
        "model": MODEL,
        "messages": [{"role": "system", "content": system}, {"role": "user", "content": user}],
        "temperature": 0.4,
        "response_format": {"type": "json_object"},
    }).encode()
    req = urllib.request.Request(URL, data=body, headers={
        "Authorization": f"Bearer {key()}",
        "Content-Type": "application/json",
    })
    t0 = time.time()
    with urllib.request.urlopen(req, timeout=timeout) as resp:
        data = json.load(resp)
    text = data["choices"][0]["message"]["content"]
    finish = data["choices"][0].get("finish_reason")
    meter.add(data.get("usage") or {}, time.time() - t0, tag)
    return text, finish


def parse_json(text):
    text = text.strip()
    if text.startswith("```"):
        text = re.sub(r"^```(?:json)?", "", text).strip()
        text = re.sub(r"```$", "", text).strip()
    try:
        return json.loads(text), True
    except Exception:
        try:
            return json.JSONDecoder().raw_decode(text)[0], False
        except Exception:
            return None, False


CATALOG_SYS = """You write a production catalog for a short drama. Reply with one JSON object and nothing else:
{"characters":[{"id":"CHR_A","name":"...","paragraph":"...","looks":[{"id":"CLK_A","name":"...","paragraph":"..."}]}],
 "locations":[{"id":"LOC_A","name":"...","paragraph":"..."}],
 "props":[{"id":"PRP_A","name":"...","paragraph":"..."}]}
Each paragraph is one prose paragraph. A look paragraph says age, face, hair, clothes and one distinguishing detail, in that order.
A location paragraph says the place, the time of day, the light, and the fixed layout of the main objects.
A prop is every object the plot picks up, puts down, hands over, wears for an action, or reads. Do not invent objects the script never uses.
Ids: characters CHR_*, looks CLK_*, locations LOC_*, props PRP_*."""

SCENE_SYS = """You draft a storyboard for one scene. Reply with one JSON object and nothing else:
{"scene":"S001","opening":"...","segments":[{"carry_in":"...","shots":[{"lines":[2,3,4],"dialogue":["S001_D01"],"size":"medium","move":"static","seconds":4,"shows":["CHR_A"],"text":"..."}]}]}
lines is the list of source line numbers that shot covers, in order.

Principles:
- A segment is one continuous video generation, at most the given seconds. Cut to a new segment when the place, the people, or the action changes enough that one clip cannot hold it.
- Cover every listed line and every dialogue id exactly once, in script order. A shot may cover several lines.
- Write each visible fact once, in the shot text: who is there, where they are, what they hold, what they do, and what changes. Do not keep a separate mark list.
- carry_in is one sentence of what is already true at the start of the segment, so the clip does not reset positions or props.
- seconds must be long enough to speak that shot's dialogue, and the shot seconds in one segment must add up to at most the limit.
- shows lists only catalog ids that the shot needs.
- Do not add events, people, or objects the script does not contain. Do not drop a pickup, a put-down, a hand-over, an entrance, an exit, or a sit or stand that the lines state.

Example, not from the test scripts. Lines: 1 小林把伞递给阿宁. 2 阿宁：谢谢. 3 小林转身出门.
Good: one shot, text says 小林把伞递到阿宁手里，阿宁接过伞说谢谢，小林转身出门. carry_in says 小林手里有伞，阿宁空手站在门内.
Bad: a later shot still says 小林手里拿着伞, after he already handed it over. Bad: the reply covers only line 1 and stops."""

REVIEW_SYS = """You review one scene's storyboard against the script. Reply with one JSON object: {"findings":[{"shot":0,"problem":"..."}]}
shot is the index of the shot in this scene, counting from 0 across segments.
Report only a real contradiction or a missing basis: a line or spoken line left out, a prop still held after the script puts it down or hands it over, a person seated after the script stands them up, an entrance or exit the lines state but the shot text does not show, or a line given to the wrong speaker.
Do not report taste, camera style, or a fact the shot text already states. If nothing is wrong, return {"findings":[]}."""

REPAIR_SYS = """You rewrite only the named shots of one scene. Reply with one JSON object: {"shots":[{"index":0,"lines":[2,3,4],"dialogue":[],"size":"medium","move":"static","seconds":4,"shows":[],"text":"..."}]}
lines is the list of source line numbers that shot covers, in order.
Keep every other shot unchanged. Fix only the named problems. Cover the same lines and dialogue ids those shots already own, unless the finding says a line or id was left out. Do not add plot."""


def paragraph_of(row):
    return (row.get("paragraph") or row.get("description") or row.get("text") or "").strip()


def normalize_catalog(cat):
    if not isinstance(cat, dict):
        return cat
    looks = [row for row in (cat.get("looks") or []) if isinstance(row, dict)]
    for row in looks:
        row["paragraph"] = paragraph_of(row)
    for c in cat.get("characters") or []:
        if not isinstance(c, dict):
            continue
        c["paragraph"] = paragraph_of(c)
        if not str(c.get("name") or "").strip():
            c["name"] = (c["paragraph"].split("，")[0] or c.get("id") or "").strip()
        nested = [row for row in (c.get("looks") or []) if isinstance(row, dict)]
        if not nested:
            token = str(c.get("id") or "").replace("CHR_", "")
            nested = [row for row in looks if token and token in str(row.get("id") or "")]
        for row in nested:
            row["paragraph"] = paragraph_of(row)
        c["looks"] = nested
    for row in (cat.get("locations") or []) + (cat.get("props") or []):
        if isinstance(row, dict):
            row["paragraph"] = paragraph_of(row)
            if not str(row.get("name") or "").strip():
                row["name"] = (row["paragraph"].split("，")[0] or row.get("id") or "").strip()
    for row in looks:
        if not str(row.get("name") or "").strip():
            row["name"] = row.get("id") or ""
    return cat


def catalog_ids(cat):
    ids = set()
    for c in cat.get("characters") or []:
        ids.add(c.get("id"))
        for look in c.get("looks") or []:
            ids.add(look.get("id"))
    for row in (cat.get("looks") or []) + (cat.get("locations") or []) + (cat.get("props") or []):
        ids.add(row.get("id"))
    ids.discard(None)
    return ids


def scene_lines_text(lines):
    rows = []
    for item in lines:
        extra = ""
        if item["kind"] == "dialogue":
            extra = f" dialogue {item['id']} {item['speaker']}"
        if item.get("camera"):
            extra += " camera " + ",".join(item["camera"])
        rows.append(f"{item['n']}| {item['text']}  [{item['sec']}s{extra}]")
    return "\n".join(rows)


def flatten(board):
    shots = []
    for seg in board.get("segments") or []:
        for shot in seg.get("shots") or []:
            shots.append(shot)
    return shots


def check_board(board, lines, ids):
    problems = []
    if not isinstance(board, dict) or not board.get("segments"):
        return ["JSON incomplete: no segments"]
    if not str(board.get("opening") or "").strip():
        problems.append("JSON incomplete: opening")
    want_lines = [x["n"] for x in lines]
    want_dlg = [x["id"] for x in lines if x.get("id")]
    got_lines, got_dlg = [], []
    for si, seg in enumerate(board["segments"]):
        if not str(seg.get("carry_in") or "").strip():
            problems.append(f"segment {si} missing carry_in")
        shots = seg.get("shots") or []
        if not shots:
            problems.append(f"segment {si} has no shots")
        total = 0.0
        for shot in shots:
            for field in ("lines", "dialogue", "size", "move", "seconds", "shows", "text"):
                if field not in shot:
                    problems.append(f"shot missing {field}")
            pair = shot.get("lines") or []
            if not (isinstance(pair, list) and pair and all(isinstance(n, int) for n in pair)):
                problems.append(f"shot lines not a list of line numbers: {pair}")
                continue
            got_lines.extend(pair)
            dlg = shot.get("dialogue") or []
            got_dlg.extend(dlg)
            need = 0.0
            by_id = {x["id"]: x for x in lines if x.get("id")}
            for did in dlg:
                if did not in by_id:
                    problems.append(f"unknown dialogue {did}")
                else:
                    need += by_id[did]["sec"]
            sec = shot.get("seconds")
            if not isinstance(sec, (int, float)) or sec <= 0:
                problems.append("shot seconds missing")
            elif sec + 1e-6 < need:
                problems.append(f"shot seconds {sec} shorter than dialogue {need:.1f}")
            else:
                total += float(sec)
            for eid in shot.get("shows") or []:
                if eid not in ids:
                    problems.append(f"unknown id {eid}")
            if not str(shot.get("text") or "").strip():
                problems.append("shot text empty")
        if total > MAX_SEG + 1e-6:
            problems.append(f"segment {si} is {total:.1f}s, over {MAX_SEG:.0f}s")
    # lines must be the scene's non-empty lines, in order, once. Heading is not required.
    if got_lines != want_lines:
        problems.append(f"line coverage {got_lines[:8]}... expected {want_lines[:8]}... ({len(got_lines)} vs {len(want_lines)})")
    if got_dlg != want_dlg:
        problems.append(f"dialogue coverage mismatch: got {len(got_dlg)} expected {len(want_dlg)}")
    return problems


def draft_chunk(meter, tag, scene, lines, catalog, prev_tail, next_head):
    user = (
        f"Scene {scene['scene']} {scene['heading']}\n"
        f"Max segment seconds: {MAX_SEG:.0f}\n"
        f"Previous scene ends: {prev_tail}\n"
        f"Next scene starts: {next_head}\n\n"
        f"Catalog:\n{json.dumps(catalog, ensure_ascii=False)}\n\n"
        f"Lines:\n{scene_lines_text(lines)}"
    )
    text, finish = chat(meter, tag, SCENE_SYS, user)
    board, clean = parse_json(text)
    return board, clean, finish, text


def merge_boards(scene_id, boards):
    segs = []
    opening = ""
    for b in boards:
        if not opening:
            opening = (b or {}).get("opening") or ""
        segs.extend((b or {}).get("segments") or [])
    return {"scene": scene_id, "opening": opening, "segments": segs}


def compile_prompt(catalog, board, seg):
    by_id = {}
    for c in catalog.get("characters") or []:
        by_id[c.get("id")] = ("character", c.get("name"), paragraph_of(c))
        for look in c.get("looks") or []:
            by_id[look.get("id")] = ("look", look.get("name") or c.get("name"), paragraph_of(look))
    for look in catalog.get("looks") or []:
        by_id.setdefault(look.get("id"), ("look", look.get("name"), paragraph_of(look)))
    for loc in catalog.get("locations") or []:
        by_id[loc.get("id")] = ("location", loc.get("name"), paragraph_of(loc))
    for prop in catalog.get("props") or []:
        by_id[prop.get("id")] = ("prop", prop.get("name"), paragraph_of(prop))
    shown = []
    for shot in seg.get("shots") or []:
        for eid in shot.get("shows") or []:
            if eid not in shown:
                shown.append(eid)
            # A shown character also needs the look paragraph the catalog wrote for them.
            for c in catalog.get("characters") or []:
                if c.get("id") == eid:
                    for look in c.get("looks") or []:
                        lid = look.get("id")
                        if lid and lid not in shown:
                            shown.append(lid)
    parts = []
    if shown:
        refs = []
        for eid in shown:
            kind, name, para = by_id.get(eid, ("id", eid, ""))
            refs.append(f"{eid} {name}: {para}".strip())
        parts.append("参考：\n" + "\n".join(refs))
    if board.get("opening"):
        parts.append("开场：" + board["opening"])
    parts.append("承接：" + (seg.get("carry_in") or ""))
    # dialogue lookup filled by caller via seg["_lines"]
    spoken = seg.get("_spoken") or {}
    for i, shot in enumerate(seg.get("shots") or [], 1):
        block = [f"镜头{i} {shot.get('size')} {shot.get('move')} {shot.get('seconds')}秒", shot.get("text") or ""]
        for did in shot.get("dialogue") or []:
            row = spoken.get(did)
            if row:
                block.append(f"{row['speaker']}：{row['said']}")
        parts.append("\n".join(block))
    return "\n\n".join(parts)


def run_one(script_path, out_dir):
    out = Path(out_dir)
    out.mkdir(parents=True, exist_ok=True)
    meter = Meter()
    t0 = time.time()
    scenes = parse_script(script_path)
    (out / "parse.json").write_text(json.dumps(scenes, ensure_ascii=False, indent=2))
    script_text = Path(script_path).read_text()
    cat_user = "Write the catalog for this script. Numbered lines:\n" + "\n".join(
        f"{i}| {line}" for i, line in enumerate(script_text.splitlines(), 1) if line.strip()
    )
    raw, finish = chat(meter, "catalog", CATALOG_SYS, cat_user)
    catalog, clean = parse_json(raw)
    retries = []
    if not catalog or not catalog.get("characters"):
        retries.append("catalog")
        raw, finish = chat(meter, "catalog-retry", CATALOG_SYS, cat_user + "\nThe previous reply was not a complete catalog. Return the JSON catalog.")
        catalog, clean = parse_json(raw)
    if not catalog:
        raise SystemExit("catalog unreadable")
    catalog = normalize_catalog(catalog)
    (out / "catalog.json").write_text(json.dumps(catalog, ensure_ascii=False, indent=2))
    ids = catalog_ids(catalog)

    jobs = []
    for i, scene in enumerate(scenes):
        prev_tail = scenes[i - 1]["lines"][-1]["text"] if i and scenes[i - 1]["lines"] else ""
        next_head = scenes[i + 1]["lines"][0]["text"] if i + 1 < len(scenes) and scenes[i + 1]["lines"] else ""
        for ci, lines in enumerate(chunks(scene)):
            jobs.append((scene, ci, lines, prev_tail, next_head))

    drafted = {}
    unclean = []
    with concurrent.futures.ThreadPoolExecutor(max_workers=6) as pool:
        futs = {
            pool.submit(draft_chunk, meter, f"draft-{scene['scene']}-{ci}", scene, lines, catalog, prev, nxt): (scene, ci, lines)
            for scene, ci, lines, prev, nxt in jobs
        }
        for fut in concurrent.futures.as_completed(futs):
            scene, ci, lines = futs[fut]
            board, clean, finish, text = fut.result()
            drafted[(scene["scene"], ci)] = (board, lines, clean, finish)
            if not clean or finish == "length":
                unclean.append(f"{scene['scene']}-{ci}:{finish}")

    boards = []
    check_fail = []
    pending = []
    for scene in scenes:
        for ci, lines in enumerate(chunks(scene)):
            board, lines, clean, finish = drafted[(scene["scene"], ci)]
            problems = check_board(board or {}, lines, ids)
            pending.append((scene, ci, lines, board, problems))
    retry_jobs = [row for row in pending if row[4]]
    retried = {}
    if retry_jobs:
        def retry_one(scene, ci, lines, problems):
            fix = (
                f"Scene {scene['scene']} {scene['heading']}\nMax segment seconds: {MAX_SEG:.0f}\n"
                f"Catalog:\n{json.dumps(catalog, ensure_ascii=False)}\n\nLines:\n{scene_lines_text(lines)}\n\n"
                "The previous draft failed these checks. Return a complete corrected JSON for these lines only:\n- "
                + "\n- ".join(problems[:12])
            )
            raw, finish = chat(meter, f"retry-{scene['scene']}-{ci}", SCENE_SYS, fix)
            board, clean = parse_json(raw)
            return board, clean, finish
        with concurrent.futures.ThreadPoolExecutor(max_workers=6) as pool:
            futs = {
                pool.submit(retry_one, scene, ci, lines, problems): (scene["scene"], ci)
                for scene, ci, lines, board, problems in retry_jobs
            }
            for fut in concurrent.futures.as_completed(futs):
                retried[futs[fut]] = fut.result()
    by_scene = {}
    for scene, ci, lines, board, problems in pending:
        if problems:
            retries.append(f"draft-{scene['scene']}-{ci}")
            board, clean, finish = retried[(scene["scene"], ci)]
            problems = check_board(board or {}, lines, ids)
            if not clean or finish == "length":
                unclean.append(f"retry-{scene['scene']}-{ci}:{finish}")
        if problems:
            check_fail.append({"scene": scene["scene"], "chunk": ci, "problems": problems})
        by_scene.setdefault(scene["scene"], {"scene": scene, "parts": [], "lines": []})
        by_scene[scene["scene"]]["parts"].append(board or {"segments": []})
        by_scene[scene["scene"]]["lines"].extend(lines)
    for scene in scenes:
        row = by_scene[scene["scene"]]
        boards.append((scene, merge_boards(scene["scene"], row["parts"]), row["lines"]))

    reviews = []
    def review_one(scene, board, lines):
        shots = flatten(board)
        listing = []
        for i, shot in enumerate(shots):
            listing.append(f"{i}| lines {shot.get('lines')} dialogue {shot.get('dialogue')} | {shot.get('text')}")
        user = (
            f"Scene {scene['scene']} {scene['heading']}\nLines:\n{scene_lines_text(lines)}\n\nShots:\n"
            + "\n".join(listing)
        )
        raw, finish = chat(meter, f"review-{scene['scene']}", REVIEW_SYS, user)
        parsed, clean = parse_json(raw)
        if not isinstance(parsed, dict) or not isinstance(parsed.get("findings"), list):
            raw, finish = chat(meter, f"review-retry-{scene['scene']}", REVIEW_SYS, user + "\nReturn {\"findings\":[...]} only.")
            parsed, clean = parse_json(raw)
        return scene["scene"], parsed, clean, finish, raw

    with concurrent.futures.ThreadPoolExecutor(max_workers=6) as pool:
        futs = [pool.submit(review_one, scene, board, lines) for scene, board, lines in boards]
        review_map = {}
        for fut in concurrent.futures.as_completed(futs):
            sid, parsed, clean, finish, raw = fut.result()
            review_map[sid] = parsed if isinstance(parsed, dict) and isinstance(parsed.get("findings"), list) else {"findings": []}
            if not clean:
                unclean.append(f"review-{sid}:{finish}")

    repaired = []
    updated = []
    for scene, board, lines in boards:
        findings = (review_map.get(scene["scene"]) or {}).get("findings") or []
        reviews.append({"scene": scene["scene"], "findings": findings})
        named = sorted({f.get("shot") for f in findings if isinstance(f.get("shot"), int)})
        if named:
            shots = flatten(board)
            user = (
                f"Scene {scene['scene']}\nLines:\n{scene_lines_text(lines)}\n\nFindings:\n"
                + "\n".join(f"- shot {f.get('shot')}: {f.get('problem')}" for f in findings)
                + "\n\nNamed shots:\n"
                + "\n".join(f"{i}| {json.dumps(shots[i], ensure_ascii=False)}" for i in named if 0 <= i < len(shots))
            )
            raw, finish = chat(meter, f"repair-{scene['scene']}", REPAIR_SYS, user)
            parsed, clean = parse_json(raw)
            if not clean:
                unclean.append(f"repair-{scene['scene']}:{finish}")
            by_index = {row.get("index"): row for row in (parsed or {}).get("shots") or []}
            cursor = 0
            for seg in board.get("segments") or []:
                for j, shot in enumerate(seg.get("shots") or []):
                    if cursor in by_index:
                        repl = by_index[cursor]
                        for field in ("lines", "dialogue", "size", "move", "seconds", "shows", "text"):
                            if field in repl:
                                shot[field] = repl[field]
                        repaired.append(cursor)
                    cursor += 1
        problems = check_board(board, lines, ids)
        if problems:
            retries.append(f"recheck-{scene['scene']}")
            # one targeted retry of the whole scene if the repair broke coverage
            raw, finish = chat(
                meter,
                f"recheck-{scene['scene']}",
                SCENE_SYS,
                f"Scene {scene['scene']} {scene['heading']}\nMax segment seconds: {MAX_SEG:.0f}\n"
                f"Catalog:\n{json.dumps(catalog, ensure_ascii=False)}\n\nLines:\n{scene_lines_text(lines)}\n\n"
                "Checks failed after review repair. Return a complete JSON for the whole scene:\n- " + "\n- ".join(problems[:12]),
            )
            board2, clean = parse_json(raw)
            if board2 and not check_board(board2, lines, ids):
                board = board2
                problems = []
            else:
                problems = check_board(board2 or board, lines, ids)
        board["_problems"] = problems
        updated.append((scene, board, lines))
    boards = updated

    spoken = {}
    for scene in scenes:
        for item in scene["lines"]:
            if item.get("id"):
                spoken[item["id"]] = item
    prompts = []
    seg_i = 0
    for scene, board, lines in boards:
        for seg in board.get("segments") or []:
            seg_i += 1
            prompt = compile_prompt(catalog, board, {**seg, "_spoken": spoken})
            seconds = sum(float(s.get("seconds") or 0) for s in seg.get("shots") or [])
            prompts.append({
                "segment": seg_i,
                "scene": scene["scene"],
                "seconds": round(seconds, 2),
                "shots": len(seg.get("shots") or []),
                "chars": len(prompt),
                "prompt": prompt,
            })
    wall = time.time() - t0
    # coverage on final boards
    line_ok = dlg_ok = True
    final_fail = []
    for scene, board, lines in boards:
        problems = check_board(board, lines, ids)
        if problems:
            final_fail.append({"scene": scene["scene"], "problems": problems})
            line_ok = False
            dlg_ok = False
    summary = {
        "script": str(script_path),
        "scenes": len(scenes),
        "segments": len(prompts),
        "shots": sum(p["shots"] for p in prompts),
        "planned_seconds": round(sum(p["seconds"] for p in prompts), 1),
        "wall_sec": round(wall, 1),
        "input_tokens": sum(c["input"] for c in meter.calls),
        "cached_tokens": sum(c["cached"] for c in meter.calls),
        "output_tokens": sum(c["output"] for c in meter.calls),
        "cny": round(meter.spent, 4),
        "calls": len(meter.calls),
        "retries": retries,
        "unclean": unclean,
        "review_findings": sum(len(r["findings"]) for r in reviews),
        "repaired_shots": repaired,
        "draft_check_failures": check_fail,
        "final_check_failures": final_fail,
        "max_prompt_chars": max((p["chars"] for p in prompts), default=0),
        "prompts_over_2000": sum(1 for p in prompts if p["chars"] > 2000),
        "prompts_over_4000": sum(1 for p in prompts if p["chars"] > 4000),
    }
    clean_boards = []
    for _, board, _ in boards:
        segs = []
        for seg in board.get("segments") or []:
            segs.append({k: v for k, v in seg.items() if not str(k).startswith("_")})
        clean_boards.append({"scene": board.get("scene"), "opening": board.get("opening"), "segments": segs, "problems": board.get("_problems")})
    (out / "boards.json").write_text(json.dumps(clean_boards, ensure_ascii=False, indent=2))
    (out / "reviews.json").write_text(json.dumps(reviews, ensure_ascii=False, indent=2))
    (out / "prompts.json").write_text(json.dumps(prompts, ensure_ascii=False, indent=2))
    (out / "calls.json").write_text(json.dumps(meter.calls, ensure_ascii=False, indent=2))
    (out / "summary.json").write_text(json.dumps(summary, ensure_ascii=False, indent=2))
    print(json.dumps(summary, ensure_ascii=False))
    return summary


if __name__ == "__main__":
    run_one(sys.argv[1], sys.argv[2])
