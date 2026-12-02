#!/usr/bin/env python3
"""Extract declarative JSON cover templates from desktop.zip and mobile.zip.

Reads 1600x1200 reference PNGs directly from zip archives (without modifying
or extracting scratch PNGs to the workspace), segments white and shadowed
stacked card slots, reconstructs off-canvas/occluded card geometry, measures
corner radius, rotation, z-index, drop shadows, and hero priority, writes
internal/templates/{desktop,mobile}/*.json, and optionally verifies fidelity
against the original reference PNGs.
"""

from __future__ import annotations

import argparse
import json
import math
import sys
import zipfile
from collections import deque
from pathlib import Path
from typing import Dict, List, Optional, Sequence, Tuple

from PIL import Image, ImageChops, ImageDraw, ImageFilter

CANVAS_W = 1600
CANVAS_H = 1200


def find_zip(explicit: Optional[str], filename: str) -> Path:
    if explicit:
        p = Path(explicit).expanduser().resolve()
        if not p.is_file():
            raise FileNotFoundError(f"Zip file not found: {p}")
        return p

    search_roots = [Path.cwd(), Path(__file__).resolve().parent]
    candidates: List[Path] = []
    for root in search_roots:
        cur = root
        for _ in range(5):
            candidates.append(cur / filename)
            if cur.parent == cur:
                break
            cur = cur.parent

    for cand in candidates:
        if cand.is_file():
            return cand.resolve()

    raise FileNotFoundError(
        f"Could not auto-discover {filename}; pass --{filename.replace('.zip', '-zip')}"
    )


def convex_hull(points: List[Tuple[float, float]]) -> List[Tuple[float, float]]:
    pts = sorted(set(points))
    if len(pts) <= 2:
        return pts

    def cross(o, a, b):
        return (a[0] - o[0]) * (b[1] - o[1]) - (a[1] - o[1]) * (b[0] - o[0])

    lower: List[Tuple[float, float]] = []
    for p in pts:
        while len(lower) >= 2 and cross(lower[-2], lower[-1], p) <= 0:
            lower.pop()
        lower.append(p)

    upper: List[Tuple[float, float]] = []
    for p in reversed(pts):
        while len(upper) >= 2 and cross(upper[-2], upper[-1], p) <= 0:
            upper.pop()
        upper.append(p)

    return lower[:-1] + upper[:-1]


def normalize_angle_45(deg: float) -> float:
    """Wrap angle modulo 90 degrees into (-45, 45]."""
    deg = ((deg + 45.0) % 90.0) - 45.0
    if deg <= -45.0:
        deg += 90.0
    return deg


def rotate_point(x: float, y: float, angle_deg: float) -> Tuple[float, float]:
    rad = math.radians(angle_deg)
    c, s = math.cos(rad), math.sin(rad)
    return (x * c - y * s, x * s + y * c)


def min_area_rect(hull: List[Tuple[float, float]]) -> Tuple[float, float, float, float, float]:
    """Return (cx, cy, w, h, angle_deg) of minimum-area bounding rectangle."""
    if not hull:
        return (0.0, 0.0, 0.0, 0.0, 0.0)
    if len(hull) == 1:
        return (hull[0][0], hull[0][1], 1.0, 1.0, 0.0)

    best_area = float("inf")
    best = (0.0, 0.0, 1.0, 1.0, 0.0)
    n = len(hull)
    for i in range(n):
        p1 = hull[i]
        p2 = hull[(i + 1) % n]
        dx = p2[0] - p1[0]
        dy = p2[1] - p1[1]
        if dx == 0 and dy == 0:
            continue
        ang = math.degrees(math.atan2(dy, dx))
        rad = math.radians(-ang)
        c, s = math.cos(rad), math.sin(rad)
        us = [p[0] * c - p[1] * s for p in hull]
        vs = [p[0] * s + p[1] * c for p in hull]
        u0, u1 = min(us), max(us)
        v0, v1 = min(vs), max(vs)
        w = u1 - u0
        h = v1 - v0
        area = w * h
        if area < best_area:
            best_area = area
            cu = 0.5 * (u0 + u1)
            cv = 0.5 * (v0 + v1)
            cx, cy = rotate_point(cu, cv, ang)
            best = (cx, cy, w, h, ang)

    cx, cy, w, h, ang = best
    ang_norm = normalize_angle_45(ang)
    rot_steps = round((ang - ang_norm) / 90.0)
    if rot_steps % 2 != 0:
        w, h = h, w
    return (cx, cy, w, h, ang_norm)


def on_border(x: float, y: float, margin: float = 6.0) -> Tuple[bool, bool, bool, bool]:
    return (
        x <= margin,
        x >= CANVAS_W - 1 - margin,
        y <= margin,
        y >= CANVAS_H - 1 - margin,
    )


def chord_support(p1: Tuple[float, float], p2: Tuple[float, float], boundary_grid: set, tol: int = 3) -> float:
    """Fraction of sample points along segment p1->p2 that lie near actual component boundary."""
    length = math.hypot(p2[0] - p1[0], p2[1] - p1[1])
    steps = max(4, int(length // 12))
    hits = 0
    for k in range(1, steps):
        t = k / steps
        sx = int(round((p1[0] * (1 - t) + p2[0] * t) / 4.0))
        sy = int(round((p1[1] * (1 - t) + p2[1] * t) / 4.0))
        found = False
        for dy in range(-tol, tol + 1):
            for dx in range(-tol, tol + 1):
                if (sx + dx, sy + dy) in boundary_grid:
                    found = True
                    break
            if found:
                break
        if found:
            hits += 1
    return hits / max(1, steps - 1)


def estimate_angle_from_hull(
    hull: List[Tuple[float, float]],
    boundary: List[Tuple[float, float]],
    fallback_ang: float,
) -> float:
    """Estimate card angle using chord-supported unclipped straight edges of the convex hull."""
    if len(hull) < 3:
        return 0.0 if abs(fallback_ang) < 1.2 else fallback_ang

    boundary_grid = {(int(round(px / 4.0)), int(round(py / 4.0))) for px, py in boundary}

    bins: Dict[int, float] = {}
    weighted_edges: List[Tuple[float, float]] = []
    n = len(hull)
    for i in range(n):
        p1 = hull[i]
        p2 = hull[(i + 1) % n]
        b1 = on_border(p1[0], p1[1], 8.0)
        b2 = on_border(p2[0], p2[1], 8.0)
        if any(a and b for a, b in zip(b1, b2)):
            continue
        dx = p2[0] - p1[0]
        dy = p2[1] - p1[1]
        length = math.hypot(dx, dy)
        if length < 36.0:
            continue
        if chord_support(p1, p2, boundary_grid, tol=2) < 0.72:
            continue
        ang = normalize_angle_45(math.degrees(math.atan2(dy, dx)))
        weighted_edges.append((ang, length))
        bucket = round(ang * 2.0)
        bins[bucket] = bins.get(bucket, 0.0) + length

    # Also measure axis-aligned boundary pixel run lengths (strong safeguard for shaded cards)
    xs_counts: Dict[int, int] = {}
    ys_counts: Dict[int, int] = {}
    for px, py in boundary:
        if any(on_border(px, py, 6.0)):
            continue
        bx = int(round(px / 2.0))
        by = int(round(py / 2.0))
        xs_counts[bx] = xs_counts.get(bx, 0) + 1
        ys_counts[by] = ys_counts.get(by, 0) + 1
    axis_run = max(max(xs_counts.values(), default=0), max(ys_counts.values(), default=0)) * 2.0

    if not weighted_edges:
        ang = 0.0 if axis_run >= 80.0 else fallback_ang
    else:
        # Prefer exact axis alignment if there is strong 0-degree straight support
        zero_weight = sum(l for a, l in weighted_edges if abs(a) <= 1.2)
        if zero_weight >= 100.0 or (axis_run >= 140.0 and zero_weight >= 40.0):
            return 0.0

        best_bucket = max(bins, key=lambda k: bins[k])
        target = best_bucket / 2.0
        sum_w = 0.0
        sum_a = 0.0
        for ang_i, l_i in weighted_edges:
            diff = ((ang_i - target + 45.0) % 90.0) - 45.0
            if abs(diff) <= 3.0:
                sum_a += (target + diff) * l_i
                sum_w += l_i
        ang = normalize_angle_45(sum_a / sum_w) if sum_w > 0 else target

    if abs(ang) < 0.9 or (abs(ang) < 1.5 and axis_run >= 60.0):
        ang = 0.0
    return ang


def rect_corners(cx: float, cy: float, w: float, h: float, ang_deg: float) -> List[Tuple[float, float]]:
    hw, hh = 0.5 * w, 0.5 * h
    local = [(-hw, -hh), (hw, -hh), (hw, hh), (-hw, hh)]
    out = []
    for lx, ly in local:
        rx, ry = rotate_point(lx, ly, ang_deg)
        out.append((cx + rx, cy + ry))
    return out


def point_in_obb(
    px: float,
    py: float,
    cx: float,
    cy: float,
    w: float,
    h: float,
    ang_deg: float,
    pad: float = 0.0,
) -> bool:
    u, v = rotate_point(px - cx, py - cy, -ang_deg)
    return abs(u) <= 0.5 * w + pad and abs(v) <= 0.5 * h + pad


def segment_components(gray: Image.Image) -> List[dict]:
    """Segment white and shadowed stacked card components at 800x600."""
    w, h = 800, 600
    im2 = gray.resize((w, h), Image.Resampling.BILINEAR)
    raw = im2.tobytes()
    blur = im2.filter(ImageFilter.GaussianBlur(radius=24)).tobytes()

    edge = bytearray(w * h)
    for y in range(1, h - 1):
        off = y * w
        for x in range(1, w - 1):
            i = off + x
            gx = abs(raw[i + 1] - raw[i - 1])
            gy = abs(raw[i + w] - raw[i - w])
            if gx >= 6 or gy >= 6:
                edge[i] = 1

    cand = bytearray(w * h)
    for i in range(w * h):
        if not edge[i]:
            v = raw[i]
            if v >= 251 or (v - blur[i] >= 4 and v >= 205):
                cand[i] = 1

    vis = bytearray(w * h)
    comps: List[dict] = []
    for i in range(w * h):
        if not cand[i] or vis[i]:
            continue
        q = deque([i])
        vis[i] = 1
        pts: List[int] = []
        max_v = 0
        sum_v = 0
        while q:
            c = q.popleft()
            pts.append(c)
            rv = raw[c]
            sum_v += rv
            if rv > max_v:
                max_v = rv
            cy, cx = divmod(c, w)
            if cx > 0 and cand[c - 1] and not vis[c - 1]:
                vis[c - 1] = 1
                q.append(c - 1)
            if cx + 1 < w and cand[c + 1] and not vis[c + 1]:
                vis[c + 1] = 1
                q.append(c + 1)
            if cy > 0 and cand[c - w] and not vis[c - w]:
                vis[c - w] = 1
                q.append(c - w)
            if cy + 1 < h and cand[c + w] and not vis[c + w]:
                vis[c + w] = 1
                q.append(c + w)

        mean_v = sum_v / len(pts)
        area_full = len(pts) * 4
        if len(pts) < 400 or max_v < 242 or mean_v < 240.5:
            continue
        if max_v < 252 and area_full < 4800:
            continue

        boundary: List[Tuple[float, float]] = []
        full_pts: List[Tuple[float, float]] = []
        pt_set = set(pts)
        for p in pts:
            py, px = divmod(p, w)
            fx, fy = px * 2.0 + 0.5, py * 2.0 + 0.5
            full_pts.append((fx, fy))
            if (
                px == 0
                or px == w - 1
                or py == 0
                or py == h - 1
                or (p - 1) not in pt_set
                or (p + 1) not in pt_set
                or (p - w) not in pt_set
                or (p + w) not in pt_set
            ):
                boundary.append((fx, fy))

        comps.append(
            {
                "area": len(pts) * 4,
                "pts": full_pts,
                "boundary": boundary,
                "max_v": max_v,
                "mean_v": sum_v / len(pts),
            }
        )
    return comps


def fit_obb_with_angle(
    pts: Sequence[Tuple[float, float]], angle_deg: float
) -> Tuple[float, float, float, float, float, float, float, float, float]:
    """Fit OBB at fixed angle_deg and return (cx, cy, w, h, ang, u0, u1, v0, v1)."""
    rad = math.radians(-angle_deg)
    c, s = math.cos(rad), math.sin(rad)
    us = [p[0] * c - p[1] * s for p in pts]
    vs = [p[0] * s + p[1] * c for p in pts]
    u0, u1 = min(us) - 1.0, max(us) + 1.0
    v0, v1 = min(vs) - 1.0, max(vs) + 1.0
    w = max(1.0, u1 - u0)
    h = max(1.0, v1 - v0)
    cx, cy = rotate_point(0.5 * (u0 + u1), 0.5 * (v0 + v1), angle_deg)
    return cx, cy, w, h, angle_deg, u0, u1, v0, v1


def init_card_geom(comp: dict, forced_ang: Optional[float] = None) -> dict:
    hull = convex_hull(comp["boundary"])
    _, _, _, _, fallback_ang = min_area_rect(hull)
    ang = forced_ang if forced_ang is not None else estimate_angle_from_hull(hull, comp["boundary"], fallback_ang)
    cx, cy, w, h, ang, u0, u1, v0, v1 = fit_obb_with_angle(comp["boundary"], ang)
    return {
        **comp,
        "hull": hull,
        "cx": cx,
        "cy": cy,
        "w": w,
        "h": h,
        "ang": ang,
        "u0": u0,
        "u1": u1,
        "v0": v0,
        "v1": v1,
    }


def merge_split_fragments(cards: List[dict]) -> List[dict]:
    """Merge shadow-detached fragments into their parent card or collinear split card."""
    cards = sorted(cards, key=lambda c: c["area"], reverse=True)
    kept: List[dict] = []
    for c in cards:
        merged = False
        for parent in kept:
            inside = sum(
                1
                for px, py in c["boundary"]
                if point_in_obb(px, py, parent["cx"], parent["cy"], parent["w"], parent["h"], parent["ang"], pad=4.0)
            )
            if c["area"] < 0.25 * parent["area"] and inside >= 0.82 * len(c["boundary"]):
                parent["pts"].extend(c["pts"])
                parent["boundary"].extend(c["boundary"])
                parent["area"] += c["area"]
                parent["max_v"] = max(parent["max_v"], c["max_v"])
                merged = True
                break
        if not merged:
            kept.append(c)

    kept = [init_card_geom(c) for c in kept]

    # Merge shaded fragments (max_v <= 254) split by a narrow shadow seam
    changed = True
    while changed:
        changed = False
        kept.sort(key=lambda c: c["area"], reverse=True)
        for i in range(len(kept)):
            if kept[i]["area"] <= 0:
                continue
            for j in range(i + 1, len(kept)):
                if kept[j]["area"] <= 0:
                    continue
                a, b = kept[i], kept[j]
                if (a["max_v"] >= 255 and a["area"] >= 35000) or (b["max_v"] >= 255 and b["area"] >= 35000):
                    continue
                if a["max_v"] >= 255 and b["max_v"] >= 255:
                    continue
                if abs(a["mean_v"] - b["mean_v"]) > 20.0 and min(a["area"], b["area"]) > 15000:
                    continue
                min_d2 = float("inf")
                step_a = max(1, len(a["boundary"]) // 80)
                step_b = max(1, len(b["boundary"]) // 80)
                for px, py in a["boundary"][::step_a]:
                    for qx, qy in b["boundary"][::step_b]:
                        d2 = (px - qx) ** 2 + (py - qy) ** 2
                        if d2 < min_d2:
                            min_d2 = d2
                if min_d2 <= 90.0 ** 2:
                    comb_pts = a["boundary"] + b["boundary"]
                    comb_hull = convex_hull(comb_pts)
                    _, _, cw, ch, _ = min_area_rect(comb_hull)
                    if cw <= max(a["w"], b["w"]) * 1.45 and ch <= max(a["h"], b["h"]) * 1.45:
                        a["pts"].extend(b["pts"])
                        a["boundary"].extend(b["boundary"])
                        a["area"] += b["area"]
                        a["max_v"] = max(a["max_v"], b["max_v"])
                        kept[i] = init_card_geom(a)
                        kept[j]["area"] = 0
                        changed = True
                        break
            if changed:
                break
        kept = [c for c in kept if c["area"] > 0]

    # Merge fragments cleanly split in half by an elevated card's shadow (tilted or same-column/row)
    if len(kept) >= 3:
        large = [c for c in kept if c["area"] >= 30000]
        if large:
            ang_counts: Dict[int, float] = {}
            for c in large:
                k = round(c["ang"])
                ang_counts[k] = ang_counts.get(k, 0.0) + c["area"]
            dom_ang = float(max(ang_counts, key=lambda k: ang_counts[k]))
            matching_large = [c for c in large if abs(normalize_angle_45(c["ang"] - dom_ang)) <= 3.0]
            max_tile_w = max((c["w"] for c in matching_large), default=800.0)
            max_tile_h = max((c["h"] for c in matching_large), default=800.0)

            kept.sort(key=lambda c: c["area"], reverse=True)
            for i in range(len(kept)):
                if kept[i]["area"] <= 0:
                    continue
                for j in range(i + 1, len(kept)):
                    if kept[j]["area"] <= 0 or kept[j]["area"] >= 45000:
                        continue
                    a, b = kept[i], kept[j]
                    # Never merge a bright top-layer hero card with a background fragment
                    if abs(a["mean_v"] - b["mean_v"]) > 8.0 and (a["mean_v"] >= 253.5 or b["mean_v"] >= 253.5):
                        continue
                    _, _, _, _, _, au0, au1, av0, av1 = fit_obb_with_angle(a["boundary"], dom_ang)
                    _, _, _, _, _, bu0, bu1, bv0, bv1 = fit_obb_with_angle(b["boundary"], dom_ang)
                    comb_w = max(au1, bu1) - min(au0, bu0)
                    comb_h = max(av1, bv1) - min(av0, bv0)

                    same_v_lane = (
                        abs(av0 - bv0) <= 36.0 or abs(av1 - bv1) <= 36.0
                    ) and (max(av0, bv0) < min(av1, bv1))
                    same_u_lane = (
                        abs(au0 - bu0) <= 36.0 or abs(au1 - bu1) <= 36.0
                    ) and (max(au0, bu0) < min(au1, bu1))
                    gap_u = max(0.0, max(au0, bu0) - min(au1, bu1))
                    gap_v = max(0.0, max(av0, bv0) - min(av1, bv1))

                    # Only merge if combined dimensions fit within a single tile (never span two column cards)
                    valid_v = same_v_lane and gap_u <= 240.0 and comb_w <= max_tile_w * 1.05 and comb_h <= max_tile_h * 1.05
                    valid_u = same_u_lane and gap_v <= 240.0 and comb_w <= max_tile_w * 1.05 and comb_h <= max_tile_h * 1.05
                    if valid_v or valid_u:
                        mid_u = (
                            0.5 * (min(au1, bu1) + max(au0, bu0))
                            if valid_v
                            else 0.5 * (max(au0, bu0) + min(au1, bu1))
                        )
                        mid_v = (
                            0.5 * (max(av0, bv0) + min(av1, bv1))
                            if valid_v
                            else 0.5 * (min(av1, bv1) + max(av0, bv0))
                        )
                        mx, my = rotate_point(mid_u, mid_v, dom_ang)
                        min_frag_mean = min(a["mean_v"], b["mean_v"])
                        blocked_by_card = any(
                            k != i and k != j and kept[k]["area"] > 45000
                            and kept[k]["mean_v"] > min_frag_mean + 1.5
                            and point_in_obb(mx, my, kept[k]["cx"], kept[k]["cy"], kept[k]["w"], kept[k]["h"], kept[k]["ang"], pad=160.0)
                            for k in range(len(kept))
                        )
                        if blocked_by_card and (b["max_v"] <= 254 or a["max_v"] <= 254):
                            a["pts"].extend(b["pts"])
                            a["boundary"].extend(b["boundary"])
                            a["area"] += b["area"]
                            a["max_v"] = max(a["max_v"], b["max_v"])
                            kept[i] = init_card_geom(a, forced_ang=dom_ang)
                            kept[j]["area"] = 0
                            break
            kept = [c for c in kept if c["area"] > 0]

    return kept


def sample_gray(px: bytes, x: float, y: float) -> float:
    ix = max(0, min(CANVAS_W - 1, int(round(x))))
    iy = max(0, min(CANVAS_H - 1, int(round(y))))
    return float(px[iy * CANVAS_W + ix])


def recover_shadowed_edges(px: bytes, cards: List[dict]) -> List[dict]:
    """Extend card sides truncated inside a smooth shadow gradient out to their true sharp step-down edge."""
    out_cards: List[dict] = []
    for ci, card in enumerate(cards):
        cx, cy, w, h, ang = card["cx"], card["cy"], card["w"], card["h"], card["ang"]
        hw, hh = 0.5 * w, 0.5 * h
        side_defs = {
            "left": ([(-hw, t * hh * 0.5) for t in (-0.6, -0.3, 0.0, 0.3, 0.6)], (-1.0, 0.0)),
            "right": ([(hw, t * hh * 0.5) for t in (-0.6, -0.3, 0.0, 0.3, 0.6)], (1.0, 0.0)),
            "top": ([(t * hw * 0.5, -hh) for t in (-0.6, -0.3, 0.0, 0.3, 0.6)], (0.0, -1.0)),
            "bottom": ([(t * hw * 0.5, hh) for t in (-0.6, -0.3, 0.0, 0.3, 0.6)], (0.0, 1.0)),
        }
        ext_map = {"left": 0.0, "right": 0.0, "top": 0.0, "bottom": 0.0}

        def find_step_ext(wx: float, wy: float, ox: float, oy: float, max_d: int, min_v_cur: float) -> Tuple[str, float]:
            for d in range(2, max_d, 2):
                tx, ty = wx + ox * d, wy + oy * d
                if tx <= 2 or tx >= CANVAS_W - 3 or ty <= 2 or ty >= CANVAS_H - 3:
                    return ("border", 0.0)
                if any(
                    oi != ci and point_in_obb(tx, ty, oc["cx"], oc["cy"], oc["w"], oc["h"], oc["ang"], pad=4.0)
                    for oi, oc in enumerate(cards)
                ):
                    return ("occ", 0.0)
                v_cur = sample_gray(px, tx, ty)
                v_nxt = sample_gray(px, tx + ox * 4, ty + oy * 4)
                if v_cur < 208.0 or (v_nxt - v_cur >= 8.0):
                    return ("occ" if v_nxt - v_cur >= 8.0 else "dark", 0.0)
                if (v_cur - v_nxt) >= 10.0 and v_cur >= min_v_cur and v_nxt <= 236.0:
                    mid = 0.5 * (v_cur + v_nxt)
                    cross_d = float(d)
                    for sub in range(d, d + 5):
                        vs = sample_gray(px, wx + ox * sub, wy + oy * sub)
                        vs2 = sample_gray(px, wx + ox * (sub + 1), wy + oy * (sub + 1))
                        if vs >= mid >= vs2:
                            cross_d = sub + (vs - mid) / max(1e-6, vs - vs2)
                            break
                    return ("step", cross_d)
            return ("miss", 0.0)

        for side, (samples, (nx, ny)) in side_defs.items():
            ox, oy = rotate_point(nx, ny, ang)
            valid = 0
            already_sharp = 0
            occluder_hits = 0
            step_exts: List[float] = []

            for lx, ly in samples:
                rx, ry = rotate_point(lx, ly, ang)
                wx, wy = cx + rx, cy + ry
                if not (6 <= wx < CANVAS_W - 6 and 6 <= wy < CANVAS_H - 6):
                    continue
                valid += 1
                v_in = max(sample_gray(px, wx - ox * d, wy - oy * d) for d in (2, 4, 6))
                v_out_near = min(sample_gray(px, wx + ox * 4, wy + oy * 4), sample_gray(px, wx + ox * 8, wy + oy * 8))
                if v_in - v_out_near >= 10.0 and v_out_near <= 240.0:
                    already_sharp += 1
                    continue
                kind, cross_d = find_step_ext(wx, wy, ox, oy, 136, 214.0)
                if kind == "occ":
                    occluder_hits += 1
                elif kind == "step":
                    step_exts.append(cross_d)

            if (
                valid >= 2
                and already_sharp == 0
                and occluder_hits == 0
                and len(step_exts) >= max(2, (valid + 1) // 2)
            ):
                step_exts.sort()
                if step_exts[-1] - step_exts[0] <= 24.0:
                    ext_map[side] = step_exts[len(step_exts) // 2]
                    continue

            # Recover partially occluded darkened sides when peeking segments share a sharp outer step
            if valid >= 2 and already_sharp == 0 and occluder_hits > 0:
                wide_t = (-0.94, -0.88, -0.80, -0.60, -0.30, 0.0, 0.30, 0.60, 0.80, 0.88, 0.94)
                wide_samples = [
                    ((-hw, t * hh) if side == "left" else (hw, t * hh) if side == "right" else (t * hw, -hh) if side == "top" else (t * hw, hh))
                    for t in wide_t
                ]
                w_sharp = 0
                w_exts: List[float] = []
                w_bg_miss = 0
                for lx, ly in wide_samples:
                    rx, ry = rotate_point(lx, ly, ang)
                    wx, wy = cx + rx, cy + ry
                    if not (6 <= wx < CANVAS_W - 6 and 6 <= wy < CANVAS_H - 6):
                        continue
                    v_in = max(sample_gray(px, wx - ox * d, wy - oy * d) for d in (2, 4, 6))
                    v_out_near = min(sample_gray(px, wx + ox * 4, wy + oy * 4), sample_gray(px, wx + ox * 8, wy + oy * 8))
                    if v_in - v_out_near >= 10.0 and v_out_near <= 240.0:
                        w_sharp += 1
                        break
                    if v_in > 232.0:
                        w_bg_miss += 1
                        continue
                    kind, cross_d = find_step_ext(wx, wy, ox, oy, 540, 210.0)
                    if kind == "step":
                        w_exts.append(cross_d)
                    elif kind != "occ":
                        w_bg_miss += 1
                if w_sharp == 0 and w_bg_miss == 0 and len(w_exts) >= 2 and max(w_exts) - min(w_exts) <= 12.0:
                    w_exts.sort()
                    ext_map[side] = w_exts[len(w_exts) // 2]

        dl = -ext_map["left"]
        dr = ext_map["right"]
        dt = -ext_map["top"]
        db = ext_map["bottom"]
        new_w = max(4.0, w + dr - dl)
        new_h = max(4.0, h + db - dt)
        du = 0.5 * (dl + dr)
        dv = 0.5 * (dt + db)
        dcx, dcy = rotate_point(du, dv, ang)
        ext_sides = {k for k, v in ext_map.items() if v > 0.0}
        out_cards.append(
            {
                **card,
                "cx": cx + dcx,
                "cy": cy + dcy,
                "w": new_w,
                "h": new_h,
                "shadow_extended": card.get("shadow_extended", False) or bool(ext_sides),
                "shadow_ext_sides": set(card.get("shadow_ext_sides", ())) | ext_sides,
            }
        )
    return out_cards


def analyze_side_and_occluders(
    px: bytes,
    card: dict,
    other_cards: Sequence[dict],
    self_idx: int,
) -> Tuple[str, Dict[str, str], List[int]]:
    """Classify each side of card and identify indices of cards that sit ABOVE this card."""
    cx, cy, w, h, ang = card["cx"], card["cy"], card["w"], card["h"], card["ang"]
    hw, hh = 0.5 * w, 0.5 * h

    side_defs = {
        "left": ([(-hw, t * hh * 0.6) for t in (-0.9, -0.45, 0, 0.45, 0.9)], (-1.0, 0.0)),
        "right": ([(hw, t * hh * 0.6) for t in (-0.9, -0.45, 0, 0.45, 0.9)], (1.0, 0.0)),
        "top": ([(t * hw * 0.6, -hh) for t in (-0.9, -0.45, 0, 0.45, 0.9)], (0.0, -1.0)),
        "bottom": ([(t * hw * 0.6, hh) for t in (-0.9, -0.45, 0, 0.45, 0.9)], (0.0, 1.0)),
    }

    states: Dict[str, str] = {}
    above_me: List[int] = []
    sharp_sides = set(card.get("sharp_sides", ())) | set(card.get("shadow_ext_sides", ()))

    for side, (samples, (nx, ny)) in side_defs.items():
        ox, oy = rotate_point(nx, ny, ang)
        canvas_hits = 0
        occ_hits = 0
        sharp_hits = 0
        valid = 0

        for lx, ly in samples:
            rx, ry = rotate_point(lx, ly, ang)
            wx, wy = cx + rx, cy + ry
            if wx <= 6 or wx >= CANVAS_W - 7 or wy <= 6 or wy >= CANVAS_H - 7:
                canvas_hits += 1
                continue
            valid += 1

            # Check intensity inside (-2..-6px) vs just outside (+4..+12px).
            # A real physical card edge facing background or a shaded gutter drops sharply
            # by >= 10 levels down to <= 240, even when darkened by a neighbor's shadow.
            v_in = max(sample_gray(px, wx - ox * d, wy - oy * d) for d in (2, 4, 6))
            v_out_near = min(sample_gray(px, wx + ox * d, wy + oy * d) for d in (4, 8, 12))

            is_sharp_free_edge = (v_in - v_out_near >= 10.0) and (v_out_near <= 240.0)
            if is_sharp_free_edge:
                sharp_hits += 1

            if not is_sharp_free_edge:
                # Stepping outward hits an occluding card across a shadow seam (including
                # shaded occluders inside their OBB with intensity >= 232).
                min_gap_v = 255.0
                for dist in range(4, 60, 4):
                    tx, ty = wx + ox * dist, wy + oy * dist
                    if not (0 <= tx < CANVAS_W and 0 <= ty < CANVAS_H):
                        break
                    tv = sample_gray(px, tx, ty)
                    if tv < min_gap_v:
                        min_gap_v = tv
                    hit_occluder = False
                    if tv >= 251.0:
                        # Do not mistake a wide clean background gutter (>=28px) for occlusion
                        if dist >= 28 and v_in >= 249.0 and min_gap_v <= 240.0 and v_in - min_gap_v >= 10.0:
                            break
                        for oi, oc in enumerate(other_cards):
                            if oi != self_idx and point_in_obb(tx, ty, oc["cx"], oc["cy"], oc["w"], oc["h"], oc["ang"], pad=6.0):
                                hit_occluder = True
                                if oi not in above_me:
                                    above_me.append(oi)
                    elif tv >= 232.0:
                        for oi, oc in enumerate(other_cards):
                            if oi != self_idx and point_in_obb(tx, ty, oc["cx"], oc["cy"], oc["w"], oc["h"], oc["ang"], pad=2.0):
                                hit_occluder = True
                                if oi not in above_me:
                                    above_me.append(oi)
                    if hit_occluder:
                        occ_hits += 1
                        break

        if sharp_hits >= 1:
            sharp_sides.add(side)

        if canvas_hits >= 3 or (canvas_hits >= 1 and valid == 0):
            states[side] = "canvas"
        elif valid > 0 and occ_hits >= max(1, (valid + 1) // 2):
            states[side] = "occluded"
        else:
            states[side] = "free"

    card["sharp_sides"] = sharp_sides
    return ("", states, above_me)


def refine_free_edges(px: bytes, card: dict, sides: Dict[str, str]) -> dict:
    """Refine free (or partially occluded sharp) edges to 1-pixel accuracy on 1600x1200."""
    cx, cy, w, h, ang = card["cx"], card["cy"], card["w"], card["h"], card["ang"]
    hw, hh = 0.5 * w, 0.5 * h
    sharp_sides = card.get("sharp_sides", set())

    def find_edge_offset(base_pts: List[Tuple[float, float]], nx: float, ny: float) -> float:
        wnx, wny = rotate_point(nx, ny, ang)
        offsets: List[float] = []
        for lx, ly in base_pts:
            rx, ry = rotate_point(lx, ly, ang)
            wx, wy = cx + rx, cy + ry
            if not (8 <= wx < CANVAS_W - 8 and 8 <= wy < CANVAS_H - 8):
                continue
            vals = [sample_gray(px, wx + wnx * d, wy + wny * d) for d in range(-6, 9)]
            in_val = max(vals[:5])
            out_val = min(vals[8:])
            if in_val - out_val < 6:
                continue
            mid = 0.5 * (in_val + out_val)
            for k in range(len(vals) - 1):
                if vals[k] >= mid >= vals[k + 1]:
                    frac = (vals[k] - mid) / max(1e-6, vals[k] - vals[k + 1])
                    offsets.append((-6 + k) + frac)
                    break
        if not offsets:
            return 0.0
        offsets.sort()
        return offsets[len(offsets) // 2]

    dl = dr = dt = db = 0.0
    free_ts = (-0.6, -0.3, 0, 0.3, 0.6)
    part_ts = (-0.8, -0.5, -0.2, 0.2, 0.5, 0.8)
    if sides["left"] == "free":
        dl = -find_edge_offset([(-hw, t * hh * 0.5) for t in free_ts], -1, 0)
    elif sides["left"] == "occluded" and "left" in sharp_sides:
        dl = -find_edge_offset([(-hw, t * hh * 0.5) for t in part_ts], -1, 0)
    if sides["right"] == "free":
        dr = find_edge_offset([(hw, t * hh * 0.5) for t in free_ts], 1, 0)
    elif sides["right"] == "occluded" and "right" in sharp_sides:
        dr = find_edge_offset([(hw, t * hh * 0.5) for t in part_ts], 1, 0)
    if sides["top"] == "free":
        dt = -find_edge_offset([(t * hw * 0.5, -hh) for t in free_ts], 0, -1)
    elif sides["top"] == "occluded" and "top" in sharp_sides:
        dt = -find_edge_offset([(t * hw * 0.5, -hh) for t in part_ts], 0, -1)
    if sides["bottom"] == "free":
        db = find_edge_offset([(t * hw * 0.5, hh) for t in free_ts], 0, 1)
    elif sides["bottom"] == "occluded" and "bottom" in sharp_sides:
        db = find_edge_offset([(t * hw * 0.5, hh) for t in part_ts], 0, 1)

    new_w = max(4.0, w + dr - dl)
    new_h = max(4.0, h + db - dt)
    du = 0.5 * (dl + dr)
    dv = 0.5 * (dt + db)
    dcx, dcy = rotate_point(du, dv, ang)
    return {**card, "cx": cx + dcx, "cy": cy + dcy, "w": new_w, "h": new_h}


def extreme_on_border_pts(
    boundary: Sequence[Tuple[float, float]],
    target_u: Optional[float],
    target_v: Optional[float],
    ref_ang: float,
) -> bool:
    """Return True if boundary pixels along the specified rotated OBB edge lie on canvas border."""
    rad = math.radians(-ref_ang)
    cc, ss = math.cos(rad), math.sin(rad)
    best_pts = []
    for px, py in boundary:
        u = px * cc - py * ss
        v = px * ss + py * cc
        if target_u is not None and abs(u - target_u) <= 10.0:
            best_pts.append((px, py))
        elif target_v is not None and abs(v - target_v) <= 10.0:
            best_pts.append((px, py))
    if not best_pts:
        return True
    border_hits = sum(1 for px, py in best_pts if any(on_border(px, py, 8.0)))
    return border_hits >= max(1, len(best_pts) // 2)


def card_uv_bounds(card: dict, ref_ang: float) -> Tuple[float, float, float, float]:
    """Return (u0, u1, v0, v1) combining original boundary and any shadow-recovered corners."""
    _, _, _, _, _, u0, u1, v0, v1 = fit_obb_with_angle(card["boundary"], ref_ang)
    if card.get("shadow_extended"):
        rad = math.radians(-ref_ang)
        cc, ss = math.cos(rad), math.sin(rad)
        corners = rect_corners(card["cx"], card["cy"], card["w"], card["h"], card["ang"])
        us = [p[0] * cc - p[1] * ss for p in corners]
        vs = [p[0] * ss + p[1] * cc for p in corners]
        u0 = min(u0, min(us))
        u1 = max(u1, max(us))
        v0 = min(v0, min(vs))
        v1 = max(v1, max(vs))
    return u0, u1, v0, v1


def reconstruct_clipped_cards(cards: List[dict], sides_list: List[Dict[str, str]], category: str) -> List[dict]:
    """Reconstruct full card geometry for canvas-clipped and occluded cards."""
    if not cards:
        return cards

    free_cards = [
        c for c, s in zip(cards, sides_list)
        if all(v == "free" for v in s.values()) and c["area"] / max(1.0, c["w"] * c["h"]) >= 0.70
    ]
    cat_ar = 16.0 / 9.0 if category == "desktop" else 9.0 / 19.5

    # Check if layout is a uniform-angle tilted grid (e.g., desktop_030/034/038/042, mobile_031/035/047/052)
    tilted_cards = [c for c in cards if abs(c["ang"]) >= 2.0 and c["area"] >= 45000]
    if tilted_cards and len(cards) >= 4:
        # Pick dominant tilt angle weighted by area
        ang_bins: Dict[int, float] = {}
        for c in tilted_cards:
            k = round(c["ang"])
            ang_bins[k] = ang_bins.get(k, 0.0) + c["area"]
        dom_k = max(ang_bins, key=lambda k: ang_bins[k])
        matching_pairs = [
            (c, s)
            for c, s in zip(cards, sides_list)
            if abs(normalize_angle_45(c["ang"] - dom_k)) <= 3.0 and c["area"] >= 45000
        ]
        if len(matching_pairs) >= 3:
            ref_ang = sorted(c["ang"] for c, _ in matching_pairs)[len(matching_pairs) // 2]
            tilted_free = [c for c in free_cards if abs(normalize_angle_45(c["ang"] - ref_ang)) <= 3.0]
            if tilted_free:
                # Use median among free tiles (excluding oversized hero card if smaller uniform tiles exist)
                ws = sorted(c["w"] for c in tilted_free)
                hs = sorted(c["h"] for c in tilted_free)
                canon_w = ws[0]
                canon_h = hs[0]
                if len(ws) >= 3:
                    canon_w = ws[len(ws) // 2]
                    canon_h = hs[len(hs) // 2]
            else:
                # Infer canonical dimensions from non-clipped orthogonal edges across tilted tiles
                unclipped_ws: List[float] = []
                unclipped_hs: List[float] = []
                obs_ws: List[float] = []
                obs_hs: List[float] = []
                for c, s in matching_pairs:
                    u0, u1, v0, v1 = card_uv_bounds(c, ref_ang)
                    obs_ws.append(u1 - u0)
                    obs_hs.append(v1 - v0)
                    u0_clip = extreme_on_border_pts(c["boundary"], u0, None, ref_ang)
                    u1_clip = extreme_on_border_pts(c["boundary"], u1, None, ref_ang)
                    v0_clip = extreme_on_border_pts(c["boundary"], None, v0, ref_ang)
                    v1_clip = extreme_on_border_pts(c["boundary"], None, v1, ref_ang)
                    if not u0_clip and not u1_clip and s["left"] != "occluded" and s["right"] != "occluded":
                        unclipped_ws.append(u1 - u0)
                    if not v0_clip and not v1_clip and s["top"] != "occluded" and s["bottom"] != "occluded":
                        unclipped_hs.append(v1 - v0)

                max_obs_w = max(obs_ws, default=0.0)
                max_obs_h = max(obs_hs, default=0.0)
                if unclipped_ws and unclipped_hs:
                    unclipped_ws.sort()
                    unclipped_hs.sort()
                    canon_w = unclipped_ws[len(unclipped_ws) // 2]
                    canon_h = unclipped_hs[len(unclipped_hs) // 2]
                elif unclipped_hs:
                    unclipped_hs.sort()
                    canon_h = unclipped_hs[len(unclipped_hs) // 2]
                    canon_w = max(max_obs_w, canon_h * cat_ar)
                elif unclipped_ws:
                    unclipped_ws.sort()
                    canon_w = unclipped_ws[len(unclipped_ws) // 2]
                    canon_h = max(max_obs_h, canon_w / cat_ar)
                else:
                    canon_w = max(max_obs_w, max_obs_h * cat_ar)
                    canon_h = max(max_obs_h, canon_w / cat_ar)

            if canon_w > 0 and canon_h > 0:
                for i, (c, s) in enumerate(zip(cards, sides_list)):
                    u0, u1, v0, v1 = card_uv_bounds(c, ref_ang)
                    w, h = u1 - u0, v1 - v0
                    # Skip cards already matching canonical tile size or oversized hero cards
                    if (abs(w - canon_w) <= 6.0 and abs(h - canon_h) <= 6.0) or w > canon_w * 1.15 or h > canon_h * 1.15:
                        continue
                    if all(v == "free" for v in s.values()) and w >= canon_w - 6.0 and h >= canon_h - 6.0:
                        continue

                    u0_clip = extreme_on_border_pts(c["boundary"], u0, None, ref_ang)
                    u1_clip = extreme_on_border_pts(c["boundary"], u1, None, ref_ang)
                    v0_clip = extreme_on_border_pts(c["boundary"], None, v0, ref_ang)
                    v1_clip = extreme_on_border_pts(c["boundary"], None, v1, ref_ang)

                    new_u0, new_u1 = u0, u1
                    new_v0, new_v1 = v0, v1
                    if u0_clip and not u1_clip:
                        new_u0 = u1 - canon_w
                    elif u1_clip and not u0_clip:
                        new_u1 = u0 + canon_w
                    elif u1 - u0 < canon_w - 3.0:
                        mid = 0.5 * (u0 + u1)
                        new_u0, new_u1 = mid - 0.5 * canon_w, mid + 0.5 * canon_w

                    if v0_clip and not v1_clip:
                        new_v0 = v1 - canon_h
                    elif v1_clip and not v0_clip:
                        new_v1 = v0 + canon_h
                    elif v1 - v0 < canon_h - 3.0:
                        mid = 0.5 * (v0 + v1)
                        new_v0, new_v1 = mid - 0.5 * canon_h, mid + 0.5 * canon_h

                    ncx, ncy = rotate_point(0.5 * (new_u0 + new_u1), 0.5 * (new_v0 + new_v1), ref_ang)
                    cards[i] = {
                        **c,
                        "cx": ncx,
                        "cy": ncy,
                        "w": new_u1 - new_u0,
                        "h": new_v1 - new_v0,
                        "ang": ref_ang,
                    }
                return cards

    # General & axis-aligned reconstruction (snapshot pre-expansion dimensions for sibling matching)
    orig_cards = list(cards)
    default_ar = cat_ar
    if free_cards:
        hero_ref = max(free_cards, key=lambda c: c["area"])
        default_ar = hero_ref["w"] / max(1.0, hero_ref["h"])

    for i, (c, s) in enumerate(zip(orig_cards, sides_list)):
        if all(v == "free" for v in s.values()):
            continue
        w, h = c["w"], c["h"]
        cx, cy, ang = c["cx"], c["cy"], c["ang"]

        same_w_heights = [
            o["h"]
            for j, (o, os) in enumerate(zip(orig_cards, sides_list))
            if j != i and abs(o["ang"] - ang) < 2.0 and os["top"] == "free" and os["bottom"] == "free"
            and abs(o["w"] - w) <= 16.0
        ]
        same_h_widths = [
            o["w"]
            for j, (o, os) in enumerate(zip(orig_cards, sides_list))
            if j != i and abs(o["ang"] - ang) < 2.0 and os["left"] == "free" and os["right"] == "free"
            and abs(o["h"] - h) <= 16.0
        ]

        target_w = w
        target_h = h
        need_w = s["left"] != "free" or s["right"] != "free"
        need_h = s["top"] != "free" or s["bottom"] != "free"

        if need_w and not need_h:
            cand_w = sorted(same_h_widths)[len(same_h_widths) // 2] if same_h_widths else h * default_ar
            target_w = max(w, cand_w)
        elif need_h and not need_w:
            cand_h = sorted(same_w_heights)[len(same_w_heights) // 2] if same_w_heights else w / default_ar
            target_h = max(h, cand_h)
        elif need_w and need_h:
            if same_w_heights:
                target_h = max(h, sorted(same_w_heights)[len(same_w_heights) // 2])
            if same_h_widths:
                target_w = max(w, sorted(same_h_widths)[len(same_h_widths) // 2])
            # Once one axis matches a sibling column/row, re-query along that resolved axis
            if target_w == w and target_h > h:
                resolved_widths = [
                    o["w"]
                    for j, (o, os) in enumerate(zip(orig_cards, sides_list))
                    if j != i and abs(o["ang"] - ang) < 2.0 and os["left"] == "free" and os["right"] == "free"
                    and abs(o["h"] - target_h) <= 16.0
                ]
                if resolved_widths:
                    target_w = max(w, sorted(resolved_widths)[len(resolved_widths) // 2])
            if target_h == h and target_w > w:
                resolved_heights = [
                    o["h"]
                    for j, (o, os) in enumerate(zip(orig_cards, sides_list))
                    if j != i and abs(o["ang"] - ang) < 2.0 and os["top"] == "free" and os["bottom"] == "free"
                    and abs(o["w"] - target_w) <= 16.0
                ]
                if resolved_heights:
                    target_h = max(h, sorted(resolved_heights)[len(resolved_heights) // 2])
            if target_w == w and target_h == h and free_cards:
                ref = max(free_cards, key=lambda x: x["area"])
                target_w = max(w, ref["w"])
                target_h = max(h, ref["h"])
            if target_w == w:
                target_w = max(w, target_h * default_ar)
            if target_h == h:
                target_h = max(h, target_w / default_ar)

        sharp_sides = c.get("sharp_sides", set())
        du = 0.0
        dv = 0.0
        if target_w > w + 0.5:
            if s["left"] == "free" and s["right"] != "free":
                du = 0.5 * (target_w - w)
            elif s["right"] == "free" and s["left"] != "free":
                du = -0.5 * (target_w - w)
            elif s["left"] == "occluded" and "left" in sharp_sides and s["right"] == "canvas":
                du = 0.5 * (target_w - w)
            elif s["right"] == "occluded" and "right" in sharp_sides and s["left"] == "canvas":
                du = -0.5 * (target_w - w)
            else:
                # Both sides non-free (e.g. occluded + canvas): align to a matching column sibling edge
                aligned_left = any(
                    j != i and abs(o["ang"] - ang) < 2.0 and os["left"] == "free"
                    and abs((o["cx"] - 0.5 * o["w"]) - (cx - 0.5 * w)) <= 24.0
                    for j, (o, os) in enumerate(zip(cards, sides_list))
                )
                aligned_right = any(
                    j != i and abs(o["ang"] - ang) < 2.0 and os["right"] == "free"
                    and abs((o["cx"] + 0.5 * o["w"]) - (cx + 0.5 * w)) <= 24.0
                    for j, (o, os) in enumerate(zip(cards, sides_list))
                )
                if aligned_left and not aligned_right:
                    du = 0.5 * (target_w - w)
                elif aligned_right and not aligned_left:
                    du = -0.5 * (target_w - w)
        if target_h > h + 0.5:
            if s["top"] == "free" and s["bottom"] != "free":
                dv = 0.5 * (target_h - h)
            elif s["bottom"] == "free" and s["top"] != "free":
                dv = -0.5 * (target_h - h)
            elif s["top"] == "occluded" and "top" in sharp_sides and s["bottom"] == "canvas":
                dv = 0.5 * (target_h - h)
            elif s["bottom"] == "occluded" and "bottom" in sharp_sides and s["top"] == "canvas":
                dv = -0.5 * (target_h - h)
            else:
                aligned_top = any(
                    j != i and abs(o["ang"] - ang) < 2.0 and os["top"] == "free"
                    and abs((o["cy"] - 0.5 * o["h"]) - (cy - 0.5 * h)) <= 24.0
                    for j, (o, os) in enumerate(zip(cards, sides_list))
                )
                aligned_bottom = any(
                    j != i and abs(o["ang"] - ang) < 2.0 and os["bottom"] == "free"
                    and abs((o["cy"] + 0.5 * o["h"]) - (cy + 0.5 * h)) <= 24.0
                    for j, (o, os) in enumerate(zip(cards, sides_list))
                )
                if aligned_top and not aligned_bottom:
                    dv = 0.5 * (target_h - h)
                elif aligned_bottom and not aligned_top:
                    dv = -0.5 * (target_h - h)

        dcx, dcy = rotate_point(du, dv, ang)
        cards[i] = {**c, "cx": cx + dcx, "cy": cy + dcy, "w": target_w, "h": target_h}

    return cards


def measure_corner_radius(px: bytes, c: dict, sides: Dict[str, str]) -> float:
    """Measure rounded-corner radius along 45-deg diagonals of unclipped corners."""
    cx, cy, w, h, ang = c["cx"], c["cy"], c["w"], c["h"], c["ang"]
    hw, hh = 0.5 * w, 0.5 * h
    corner_specs = [
        ((-hw, -hh), (1.0 / math.sqrt(2), 1.0 / math.sqrt(2)), ("left", "top")),
        ((hw, -hh), (-1.0 / math.sqrt(2), 1.0 / math.sqrt(2)), ("right", "top")),
        ((hw, hh), (-1.0 / math.sqrt(2), -1.0 / math.sqrt(2)), ("right", "bottom")),
        ((-hw, hh), (1.0 / math.sqrt(2), -1.0 / math.sqrt(2)), ("left", "bottom")),
    ]
    radii: List[float] = []
    max_r = min(w, h) * 0.45
    for (lx, ly), (dx, dy), (s1, s2) in corner_specs:
        if sides[s1] != "free" or sides[s2] != "free":
            continue
        rx, ry = rotate_point(lx, ly, ang)
        wx, wy = cx + rx, cy + ry
        if not (4 <= wx < CANVAS_W - 4 and 4 <= wy < CANVAS_H - 4):
            continue
        idx_x, idx_y = rotate_point(dx, dy, ang)
        inside_ref = sample_gray(px, wx + idx_x * min(max_r, 80.0), wy + idx_y * min(max_r, 80.0))
        out_ref = sample_gray(px, wx - idx_x * 4.0, wy - idx_y * 4.0)
        if inside_ref - out_ref < 6:
            continue
        thresh = 0.5 * (inside_ref + out_ref)
        d_cross = None
        for step in range(0, int(min(120.0, max_r))):
            v = sample_gray(px, wx + idx_x * step, wy + idx_y * step)
            if v >= thresh:
                if step == 0:
                    d_cross = 0.0
                else:
                    v_prev = sample_gray(px, wx + idx_x * (step - 1), wy + idx_y * (step - 1))
                    frac = (thresh - v_prev) / max(1e-6, v - v_prev)
                    d_cross = (step - 1) + frac
                break
        if d_cross is not None:
            r_est = d_cross / (math.sqrt(2.0) - 1.0)
            if 0.0 <= r_est <= max_r:
                radii.append(r_est)

    if radii:
        radii.sort()
        return round(radii[len(radii) // 2], 1)
    return 0.0


def measure_shadow(
    px: bytes,
    c: dict,
    other_cards: Sequence[dict],
    self_idx: int,
    sides: Dict[str, str],
    is_occluded_by_any: bool,
    is_occluding_any: bool,
) -> dict:
    """Estimate drop shadow preset and numeric parameters outside all free edges.

    Probes every free side (bottom, right, left, top). Neighbor-halo rejection
    (darkening rising toward a distant halo) is only applied when another card lies
    near that probe direction, so offset floor shadows on single-card or open
    edges (e.g., desktop_003, mobile_002) are preserved accurately.
    """
    cx, cy, w, h, ang = c["cx"], c["cy"], c["w"], c["h"], c["ang"]
    hw, hh = 0.5 * w, 0.5 * h

    edge_groups = []
    if sides["bottom"] == "free":
        edge_groups.append(([((-0.42 * hw, hh), (0.0, 1.0)), ((0.0, hh), (0.0, 1.0)), ((0.42 * hw, hh), (0.0, 1.0))], True))
    if sides["right"] == "free":
        edge_groups.append(([((hw, -0.42 * hh), (1.0, 0.0)), ((hw, 0.0), (1.0, 0.0)), ((hw, 0.42 * hh), (1.0, 0.0))], True))
    if sides["left"] == "free":
        edge_groups.append(([((-hw, -0.42 * hh), (-1.0, 0.0)), ((-hw, 0.0), (-1.0, 0.0)), ((-hw, 0.42 * hh), (-1.0, 0.0))], False))
    if sides["top"] == "free":
        edge_groups.append(([((-0.42 * hw, -hh), (0.0, -1.0)), ((0.0, -hh), (0.0, -1.0)), ((0.42 * hw, -hh), (0.0, -1.0))], False))

    best_drop = 0.0
    peak_dist = 0.0
    multi_card = len(other_cards) > 1
    for probes, allow_occluding_shade in edge_groups:
        edge_drops: List[Tuple[float, float]] = []
        saw_clean_unshaded = False
        saw_shaded_interior = False

        for (lx, ly), (nx, ny) in probes:
            rx, ry = rotate_point(lx, ly, ang)
            wx, wy = cx + rx, cy + ry
            if not (4 <= wx < CANVAS_W - 4 and 4 <= wy < CANVAS_H - 4):
                continue
            wnx, wny = rotate_point(nx, ny, ang)
            v_in = sample_gray(px, wx - wnx * 5, wy - wny * 5)
            min_v_in = 240.0 if (is_occluding_any and allow_occluding_shade) else 250.0
            if v_in < min_v_in:
                saw_shaded_interior = True
                continue

            has_nb_in_dir = multi_card and any(
                oi != self_idx
                and point_in_obb(
                    wx + wnx * dd, wy + wny * dd,
                    oc["cx"], oc["cy"], oc["w"], oc["h"], oc["ang"], pad=160.0,
                )
                for oi, oc in enumerate(other_cards)
                for dd in (24, 64, 112, 160)
            )

            near_min = 255.0
            near_peak_d = 0.0
            far_min = 255.0
            far_peak_d = 0.0
            has_near = False
            max_d = 70 if has_nb_in_dir else 160
            for d in range(4, max_d, 2):
                tx, ty = wx + wnx * d, wy + wny * d
                if not (0 <= tx < CANVAS_W and 0 <= ty < CANVAS_H):
                    break
                v = sample_gray(px, tx, ty)
                if d >= 6 and (
                    v >= 250.0
                    or any(
                        oi != self_idx
                        and point_in_obb(tx, ty, oc["cx"], oc["cy"], oc["w"], oc["h"], oc["ang"], pad=8.0)
                        for oi, oc in enumerate(other_cards)
                    )
                ):
                    break
                if d <= 14:
                    has_near = True
                    if v < near_min:
                        near_min = v
                        near_peak_d = float(d)
                else:
                    if v < far_min:
                        far_min = v
                        far_peak_d = float(d)

            if not has_near:
                continue
            near_drop = max(0.0, 238.0 - near_min)
            overall_drop = max(0.0, 238.0 - min(near_min, far_min))
            if has_nb_in_dir:
                if near_drop <= 2.5:
                    saw_clean_unshaded = True
                # Reject darkening that intensifies far from the card edge toward a neighbor halo
                if near_drop < 5.0 or far_min < near_min - 1.0:
                    continue
            else:
                if overall_drop < 5.0:
                    saw_clean_unshaded = True
                    continue
            probe_min = min(near_min, far_min)
            probe_peak_d = near_peak_d if near_min <= far_min else far_peak_d
            edge_drops.append((max(0.0, 238.0 - probe_min), probe_peak_d))

        # A card's own cast shadow does not leave one end completely clean while another end is shaded
        if not edge_drops or (saw_clean_unshaded and (saw_shaded_interior or len(edge_drops) < 2)):
            continue
        if len(edge_drops) >= 2 or (not saw_clean_unshaded and not saw_shaded_interior and len(edge_drops) == 1):
            edge_drops.sort(key=lambda x: x[0])
            med_drop, med_d = edge_drops[len(edge_drops) // 2]
            if med_drop > best_drop:
                best_drop = med_drop
                peak_dist = med_d

    if best_drop < 5.0 or (is_occluded_by_any and best_drop < 10.0 and c["max_v"] < 254):
        return {"preset": "none"}

    opacity = round(min(0.45, best_drop / 238.0), 3)
    if best_drop < 14.0:
        preset, blur, off_y = "sm", 24.0, max(8.0, round(peak_dist * 0.6))
    elif best_drop < 26.0:
        preset, blur, off_y = "md", 42.0, max(16.0, round(peak_dist * 0.7))
    elif best_drop < 38.0:
        preset, blur, off_y = "lg", 64.0, max(24.0, round(peak_dist * 0.8))
    else:
        preset, blur, off_y = "xl", 84.0, max(32.0, round(peak_dist * 0.9))

    return {
        "preset": preset,
        "blur": blur,
        "offsetX": 0.0,
        "offsetY": off_y,
        "opacity": opacity,
        "color": "#000000",
        "_raw_drop": best_drop,
    }


def compute_z_indices(
    px: bytes,
    cards: List[dict],
    above_lists: List[List[int]],
    shadows: List[dict],
) -> List[int]:
    """Infer zIndex draw order from occlusion relations, shadow elevation, and prominence."""
    n = len(cards)
    if n == 0:
        return []

    edges = {i: set() for i in range(n)}
    # Direct occlusion edges detected via shadow-gradient asymmetry: j is above i -> i -> j
    for i, above in enumerate(above_lists):
        for j in above:
            if j != i:
                edges[i].add(j)

    # Also inspect any overlapping OBB pairs not yet ordered
    for i in range(n):
        for j in range(i + 1, n):
            if j in edges[i] or i in edges[j]:
                continue
            ci, cj = cards[i], cards[j]
            bb_i = rect_corners(ci["cx"], ci["cy"], ci["w"], ci["h"], ci["ang"])
            bb_j = rect_corners(cj["cx"], cj["cy"], cj["w"], cj["h"], cj["ang"])
            x0 = max(0, int(max(min(p[0] for p in bb_i), min(p[0] for p in bb_j))))
            x1 = min(CANVAS_W - 1, int(min(max(p[0] for p in bb_i), max(p[0] for p in bb_j))))
            y0 = max(0, int(max(min(p[1] for p in bb_i), min(p[1] for p in bb_j))))
            y1 = min(CANVAS_H - 1, int(min(max(p[1] for p in bb_i), max(p[1] for p in bb_j))))
            if x1 - x0 < 6 or y1 - y0 < 6:
                continue

            if ci["max_v"] >= 254 and cj["max_v"] < 252:
                edges[j].add(i)
                continue
            if cj["max_v"] >= 254 and ci["max_v"] < 252:
                edges[i].add(j)
                continue

            ratio_i = ci["area"] / max(1.0, ci["w"] * ci["h"])
            ratio_j = cj["area"] / max(1.0, cj["w"] * cj["h"])
            if abs(ratio_i - ratio_j) > 0.2:
                if ratio_i > ratio_j:
                    edges[j].add(i)
                else:
                    edges[i].add(j)

    def has_path(src: int, dst: int) -> bool:
        seen = {src}
        q = deque([src])
        while q:
            u = q.popleft()
            if u == dst:
                return True
            for v in edges[u]:
                if v not in seen:
                    seen.add(v)
                    q.append(v)
        return False

    shadow_rank = {"none": 0, "sm": 1, "md": 2, "lg": 3, "xl": 4}
    sh_lvls = [shadow_rank.get(s.get("preset", "none"), 0) for s in shadows]
    sh_ops = [float(s.get("opacity", 0.0)) for s in shadows]

    # Order stronger-shadowed / elevated cards above flat or weakly-shadowed cards without cycles
    for i in range(n):
        for j in range(n):
            if i == j:
                continue
            higher_shadow = (sh_lvls[i] < sh_lvls[j]) or (
                sh_lvls[i] == sh_lvls[j] > 0 and sh_ops[i] + 0.025 < sh_ops[j]
            )
            if higher_shadow and not has_path(j, i):
                edges[i].add(j)

    def card_prominence(idx: int) -> float:
        c = cards[idx]
        dist_center = math.hypot(c["cx"] - CANVAS_W * 0.5, c["cy"] - CANVAS_H * 0.5)
        is_bright = 1.0 if c["max_v"] >= 254 else 0.0
        return is_bright * 4_000_000 + sh_lvls[idx] * 1_200_000 + c["area"] - dist_center * 350.0

    indeg = [0] * n
    for u in range(n):
        for v in edges[u]:
            indeg[v] += 1

    z_order: List[int] = []
    avail = [i for i in range(n) if indeg[i] == 0]
    while len(z_order) < n:
        if not avail:
            rem = [i for i in range(n) if i not in z_order]
            rem.sort(key=lambda idx: (sh_lvls[idx], sh_ops[idx], card_prominence(idx)))
            pick = rem[0]
        else:
            avail.sort(
                key=lambda idx: (
                    sh_lvls[idx],
                    sh_ops[idx],
                    card_prominence(idx),
                    round(cards[idx]["cy"], -1),
                    round(cards[idx]["cx"], -1),
                )
            )
            pick = avail.pop(0)
        z_order.append(pick)
        for v in edges[pick]:
            indeg[v] -= 1
            if indeg[v] == 0 and v not in z_order and v not in avail:
                avail.append(v)

    z_map = [0] * n
    for rank, idx in enumerate(z_order, start=1):
        z_map[idx] = rank
    return z_map


def choose_hero(cards: List[dict], z_indices: List[int], shadows: List[dict]) -> int:
    best_idx = 0
    best_score = -float("inf")
    max_z = max(z_indices) if z_indices else 1
    shadow_rank = {"none": 0, "sm": 1, "md": 2, "lg": 3, "xl": 4}
    for i, c in enumerate(cards):
        vis_area = c["area"]
        dist_center = math.hypot(c["cx"] - CANVAS_W * 0.5, c["cy"] - CANVAS_H * 0.5)
        sh_lvl = shadow_rank.get(shadows[i].get("preset", "none"), 0)
        is_top_z = 1.0 if z_indices[i] == max_z and len(cards) > 1 else 0.0
        is_bright = 1.0 if c["max_v"] >= 254 else 0.0
        score = (
            is_bright * 4_000_000
            + sh_lvl * 1_200_000
            + is_top_z * 900_000
            + vis_area
            - dist_center * 350.0
        )
        if score > best_score:
            best_score = score
            best_idx = i
    return best_idx


def build_tags(cards: List[dict], shadows: List[dict], z_indices: List[int]) -> List[str]:
    n = len(cards)
    tags: List[str] = []
    if n == 1:
        tags.append("single")
    elif n == 2:
        tags.append("duo")
    elif n == 3:
        tags.append("trio")
    elif n <= 5:
        tags.append("grid")
    else:
        tags.append("masonry")

    if any(abs(c["ang"]) >= 1.0 for c in cards):
        tags.append("tilted")
    if any(s.get("preset", "none") != "none" for s in shadows):
        tags.append("shadow")
    if len(cards) > 1 and len(set(z_indices)) > 1 and any(
        s.get("preset", "none") != "none" for s in shadows
    ):
        tags.append("layered")
    if any(
        c["cx"] - 0.5 * c["w"] < 0
        or c["cx"] + 0.5 * c["w"] > CANVAS_W
        or c["cy"] - 0.5 * c["h"] < 0
        or c["cy"] + 0.5 * c["h"] > CANVAS_H
        for c in cards
    ):
        tags.append("bleed")
    return tags


def extract_template(im: Image.Image, tmpl_id: str, name: str, category: str) -> dict:
    gray = im.convert("L")
    px = gray.tobytes()

    raw_comps = segment_components(gray)
    cards = [init_card_geom(c) for c in raw_comps]
    cards = merge_split_fragments(cards)
    cards = recover_shadowed_edges(px, cards)

    side_infos = [analyze_side_and_occluders(px, c, cards, idx) for idx, c in enumerate(cards)]
    sides_list = [info[1] for info in side_infos]
    above_lists = [info[2] for info in side_infos]

    cards = [refine_free_edges(px, c, s) for c, s in zip(cards, sides_list)]

    # Measure shadows and corner radii on exact pre-extrapolation edges
    radii = [measure_corner_radius(px, c, s) for c, s in zip(cards, sides_list)]
    nonzero_radii = [
        r for r, c, s in zip(radii, cards, sides_list)
        if 0 < r <= min(c["w"], c["h"]) * 0.25 and all(v == "free" for v in s.values())
    ]
    if not nonzero_radii:
        nonzero_radii = [r for r, c in zip(radii, cards) if 0 < r <= min(c["w"], c["h"]) * 0.25]
    canon_radius = sorted(nonzero_radii)[len(nonzero_radii) // 2] if nonzero_radii else 24.0
    for i, c in enumerate(cards):
        if radii[i] <= 0.0 or radii[i] > min(c["w"], c["h"]) * 0.25:
            radii[i] = canon_radius

    occluding_set = {
        oi
        for j, ab in enumerate(above_lists)
        for oi in ab
        if cards[j]["mean_v"] < cards[oi]["mean_v"] - 1.5
    }
    shadows = [
        measure_shadow(px, c, cards, i, s, len(above_lists[i]) > 0, i in occluding_set)
        for i, (c, s) in enumerate(zip(cards, sides_list))
    ]
    # Suppress ultra-weak neighbor hero halo leaks (<9 levels) when an elevated neighbor casts >=24 levels
    max_shadow_drop = max((sh.get("_raw_drop", 0.0) for sh in shadows), default=0.0)
    for i, sh in enumerate(shadows):
        raw_drop = sh.pop("_raw_drop", 0.0)
        if sh.get("preset") == "sm" and max_shadow_drop >= 24.0 and raw_drop < 9.0:
            shadows[i] = {"preset": "none"}

    cards = reconstruct_clipped_cards(cards, sides_list, category)
    for i, c in enumerate(cards):
        max_r = round(min(c["w"], c["h"]) * 0.49, 1)
        if radii[i] > max_r:
            radii[i] = max_r

    z_indices = compute_z_indices(px, cards, above_lists, shadows)
    hero_idx = choose_hero(cards, z_indices, shadows)

    order = list(range(len(cards)))
    order.sort(key=lambda i: (round(cards[i]["cy"] / 40.0), round(cards[i]["cx"] / 40.0), -z_indices[i]))

    slots = []
    for slot_num, idx in enumerate(order, start=1):
        c = cards[idx]
        x = round(c["cx"] - 0.5 * c["w"], 1)
        y = round(c["cy"] - 0.5 * c["h"], 1)
        slots.append(
            {
                "id": f"slot_{slot_num}",
                "x": x,
                "y": y,
                "width": round(c["w"], 1),
                "height": round(c["h"], 1),
                "rotation": round(c["ang"], 2),
                "radius": round(radii[idx], 1),
                "opacity": 1.0,
                "zIndex": z_indices[idx],
                "hero": 1 if idx == hero_idx else 0,
                "shadow": shadows[idx],
            }
        )

    tags = build_tags(cards, shadows, z_indices)
    return {
        "id": tmpl_id,
        "name": name,
        "category": category,
        "tags": tags,
        "width": CANVAS_W,
        "height": CANVAS_H,
        "slots": slots,
    }


def render_mask_from_template(tmpl: dict) -> Image.Image:
    """Render reconstructed white-card mask (L mode, 0/255) from extracted SlotSpecs."""
    canvas = Image.new("L", (CANVAS_W, CANVAS_H), 0)
    slots_sorted = sorted(tmpl["slots"], key=lambda s: s["zIndex"])
    for slot in slots_sorted:
        w = max(1, int(round(slot["width"])))
        h = max(1, int(round(slot["height"])))
        r = max(0, min(int(round(slot["radius"])), min(w, h) // 2))
        rot = slot["rotation"]
        cx = slot["x"] + 0.5 * slot["width"]
        cy = slot["y"] + 0.5 * slot["height"]

        if abs(rot) < 0.01:
            draw = ImageDraw.Draw(canvas)
            x0 = int(round(slot["x"]))
            y0 = int(round(slot["y"]))
            draw.rounded_rectangle([x0, y0, x0 + w - 1, y0 + h - 1], radius=r, fill=255)
        else:
            patch = Image.new("L", (w, h), 0)
            pdraw = ImageDraw.Draw(patch)
            pdraw.rounded_rectangle([0, 0, w - 1, h - 1], radius=r, fill=255)
            rot_patch = patch.rotate(-rot, resample=Image.Resampling.BILINEAR, expand=True)
            px = int(round(cx - rot_patch.width * 0.5))
            py = int(round(cy - rot_patch.height * 0.5))
            canvas.paste(255, (px, py), rot_patch)
    return canvas


def compute_fidelity_metrics(orig: Image.Image, pred_mask: Image.Image) -> Tuple[float, float, float]:
    """Compute (white_recall, non_card_spill, card_iou) comparing reconstructed mask vs original PNG.

    Uses full-resolution card-edge barriers plus an exterior shadow/background flood
    from #EEEEEE plateaus so darkened card interiors are retained while gt_card cannot
    leak outward across low-gradient shadow transitions into exterior shadow zones.
    """
    w, h = 800, 600
    gray_full = orig.convert("L")
    edge_full = ImageChops.difference(
        gray_full.filter(ImageFilter.MaxFilter(3)),
        gray_full.filter(ImageFilter.MinFilter(3)),
    ).filter(ImageFilter.MaxFilter(3))
    eb = edge_full.resize((w, h), Image.Resampling.NEAREST).tobytes()
    rb = gray_full.resize((w, h), Image.Resampling.NEAREST).tobytes()
    pb = pred_mask.resize((w, h), Image.Resampling.NEAREST).tobytes()

    barrier = bytearray(1 if eb[i] >= 6 else 0 for i in range(w * h))

    # Exclude flat #EEEEEE canvas plateaus (exact-238 background, including smaller
    # border pockets between tilted cards where exact-238 ratio >= 0.80) without
    # cutting off thin <= 55% exact-238 gradient bands inside shadowed cards.
    clean_bg = bytearray(w * h)
    vis_bg = bytearray(w * h)
    for i in range(w * h):
        if vis_bg[i] or not (236 <= rb[i] <= 240 and eb[i] <= 3):
            continue
        cq = deque([i])
        vis_bg[i] = 1
        pts: List[int] = []
        exact_238 = 0
        while cq:
            c = cq.popleft()
            pts.append(c)
            if rb[c] == 238:
                exact_238 += 1
            cy, cx = divmod(c, w)
            if cx > 0 and not vis_bg[c - 1] and 236 <= rb[c - 1] <= 240 and eb[c - 1] <= 3:
                vis_bg[c - 1] = 1
                cq.append(c - 1)
            if cx + 1 < w and not vis_bg[c + 1] and 236 <= rb[c + 1] <= 240 and eb[c + 1] <= 3:
                vis_bg[c + 1] = 1
                cq.append(c + 1)
            if cy > 0 and not vis_bg[c - w] and 236 <= rb[c - w] <= 240 and eb[c - w] <= 3:
                vis_bg[c - w] = 1
                cq.append(c - w)
            if cy + 1 < h and not vis_bg[c + w] and 236 <= rb[c + w] <= 240 and eb[c + w] <= 3:
                vis_bg[c + w] = 1
                cq.append(c + w)
        ratio_238 = exact_238 / len(pts)
        if (len(pts) >= 2500 and ratio_238 >= 0.65) or (len(pts) >= 80 and ratio_238 >= 0.80):
            for p_idx in pts:
                clean_bg[p_idx] = 1
                barrier[p_idx] = 1

    # Flood exterior shadow/fade zones outward from #EEEEEE clean_bg across smooth (eb < 6)
    # gradients below pure-white card threshold (< 250) so gt_card cannot swallow shadows.
    exterior = bytearray(clean_bg)
    eq = deque(i for i in range(w * h) if clean_bg[i])
    while eq:
        c = eq.popleft()
        cy, cx = divmod(c, w)
        if cx > 0 and not exterior[c - 1] and not barrier[c - 1] and rb[c - 1] < 250:
            exterior[c - 1] = 1
            eq.append(c - 1)
        if cx + 1 < w and not exterior[c + 1] and not barrier[c + 1] and rb[c + 1] < 250:
            exterior[c + 1] = 1
            eq.append(c + 1)
        if cy > 0 and not exterior[c - w] and not barrier[c - w] and rb[c - w] < 250:
            exterior[c - w] = 1
            eq.append(c - w)
        if cy + 1 < h and not exterior[c + w] and not barrier[c + w] and rb[c + w] < 250:
            exterior[c + w] = 1
            eq.append(c + w)

    # Connected components of non-barrier, non-exterior regions: max_v >= 245 identifies cards
    gt_card = bytearray(w * h)
    vis = bytearray(w * h)
    for i in range(w * h):
        if barrier[i] or exterior[i] or vis[i]:
            continue
        cq = deque([i])
        vis[i] = 1
        pts = []
        max_v = 0
        while cq:
            c = cq.popleft()
            pts.append(c)
            if rb[c] > max_v:
                max_v = rb[c]
            cy, cx = divmod(c, w)
            if cx > 0 and not barrier[c - 1] and not exterior[c - 1] and not vis[c - 1]:
                vis[c - 1] = 1
                cq.append(c - 1)
            if cx + 1 < w and not barrier[c + 1] and not exterior[c + 1] and not vis[c + 1]:
                vis[c + 1] = 1
                cq.append(c + 1)
            if cy > 0 and not barrier[c - w] and not exterior[c - w] and not vis[c - w]:
                vis[c - w] = 1
                cq.append(c - w)
            if cy + 1 < h and not barrier[c + w] and not exterior[c + w] and not vis[c + w]:
                vis[c + w] = 1
                cq.append(c + w)
        if max_v >= 245 and len(pts) >= 150:
            for p_idx in pts:
                gt_card[p_idx] = 1

    for i in range(w * h):
        if (barrier[i] or exterior[i]) and rb[i] >= 250 and not clean_bg[i]:
            gt_card[i] = 1
        elif barrier[i] and rb[i] >= 246 and not clean_bg[i] and not exterior[i]:
            gt_card[i] = 1

    white_total = 0
    white_hit = 0
    non_card_spill = 0
    inter = 0
    union = 0

    for i in range(w * h):
        v = rb[i]
        p = pb[i] >= 128
        is_white = v >= 250
        is_card = gt_card[i] == 1
        if is_white:
            white_total += 1
            if p:
                white_hit += 1
        if p and not is_card and v < 252:
            non_card_spill += 1
        if is_card or p:
            union += 1
            if is_card and p:
                inter += 1

    white_recall = white_hit / white_total if white_total > 0 else 1.0
    spill_rate = non_card_spill / (w * h)
    card_iou = inter / max(1, union)
    return white_recall, spill_rate, card_iou


def build_verify_preview(orig: Image.Image, tmpl: dict) -> Image.Image:
    """Create side-by-side thumbnail (orig left, reconstructed colored slots right)."""
    tw, th = 240, 180
    left = orig.convert("RGB").resize((tw, th), Image.Resampling.BOX)

    rec = Image.new("RGB", (CANVAS_W, CANVAS_H), (238, 238, 238))
    palette = [
        (59, 130, 246),
        (16, 185, 129),
        (245, 158, 11),
        (239, 68, 68),
        (139, 92, 246),
        (236, 72, 153),
        (20, 184, 166),
        (249, 115, 22),
    ]
    slots_sorted = sorted(tmpl["slots"], key=lambda s: s["zIndex"])
    for k, slot in enumerate(slots_sorted):
        w = max(1, int(round(slot["width"])))
        h = max(1, int(round(slot["height"])))
        r = max(0, min(int(round(slot["radius"])), min(w, h) // 2))
        rot = slot["rotation"]
        cx = slot["x"] + 0.5 * slot["width"]
        cy = slot["y"] + 0.5 * slot["height"]
        col = (255, 255, 255) if slot["hero"] == 1 else palette[k % len(palette)]
        border = (220, 38, 38) if slot["hero"] == 1 else (30, 41, 59)

        patch = Image.new("RGBA", (w, h), (0, 0, 0, 0))
        pdraw = ImageDraw.Draw(patch)
        pdraw.rounded_rectangle([0, 0, w - 1, h - 1], radius=r, fill=col + (255,), outline=border + (255,), width=4)
        rot_patch = patch.rotate(-rot, resample=Image.Resampling.BILINEAR, expand=True)
        px = int(round(cx - rot_patch.width * 0.5))
        py = int(round(cy - rot_patch.height * 0.5))
        rec.paste(rot_patch, (px, py), rot_patch)

    right = rec.resize((tw, th), Image.Resampling.BOX)
    pair = Image.new("RGB", (tw * 2 + 4, th), (180, 180, 180))
    pair.paste(left, (0, 0))
    pair.paste(right, (tw + 4, 0))
    return pair


REGRESSION_SHADOW_TARGETS = (
    "desktop_002",
    "desktop_003",
    "mobile_002",
    "mobile_008",
    "mobile_035",
    "mobile_036",
)


def validate_template_invariants(tmpl: dict, recall: float, spill: float, iou: float) -> List[str]:
    """Return structural and fidelity violation messages for a single template."""
    errs: List[str] = []
    slots = tmpl.get("slots", [])
    if not slots:
        return [f"{tmpl['id']}: has 0 slots"]
    heroes = [s for s in slots if s.get("hero") == 1]
    if len(heroes) != 1:
        errs.append(f"{tmpl['id']}: hero count={len(heroes)}, want 1")
    else:
        max_z = max(s["zIndex"] for s in slots)
        if heroes[0]["zIndex"] < max_z:
            errs.append(f"{tmpl['id']}: hero zIndex={heroes[0]['zIndex']} < max_z={max_z}")

    for s in slots:
        w, h = s["width"], s["height"]
        if w <= 0 or h <= 0:
            errs.append(f"{tmpl['id']} {s['id']}: non-positive dims {w}x{h}")
            continue
        ar = max(w / h, h / w)
        if ar > 3.2:
            errs.append(f"{tmpl['id']} {s['id']}: distorted aspect ratio {ar:.2f} ({w}x{h})")
        if s["radius"] > min(w, h) * 0.5 + 0.1:
            errs.append(f"{tmpl['id']} {s['id']}: radius {s['radius']} > min(w,h)/2 ({min(w, h)/2:.1f})")

    if iou < 0.90:
        errs.append(f"{tmpl['id']}: strict card_iou={iou:.4f} < 0.90")
    if recall < 0.99:
        errs.append(f"{tmpl['id']}: white_recall={recall:.4f} < 0.99")
    if spill > 0.012:
        errs.append(f"{tmpl['id']}: non_card_spill={spill:.4f} > 0.012")

    if tmpl["id"] in REGRESSION_SHADOW_TARGETS:
        if iou < 0.98:
            errs.append(f"{tmpl['id']}: regression target card_iou={iou:.4f} < 0.98")
        if len(heroes) == 1:
            hero_sh = heroes[0].get("shadow", {}).get("preset", "none")
            if hero_sh == "none":
                errs.append(f"{tmpl['id']}: regression target hero {heroes[0]['id']} has shadow preset=none")
        if "shadow" not in tmpl.get("tags", []):
            errs.append(f"{tmpl['id']}: regression target missing 'shadow' tag")
        if len(slots) > 1 and "layered" not in tmpl.get("tags", []):
            errs.append(f"{tmpl['id']}: regression target missing 'layered' tag")
    return errs


def process_archive(
    zip_path: Path,
    category: str,
    out_dir: Path,
    verify_dir: Optional[Path],
    quiet: bool,
    verify_only: bool = False,
) -> Tuple[List[Tuple[str, int, float, float, float, Optional[dict]]], List[str]]:
    cat_dir = out_dir / category
    if not verify_only:
        cat_dir.mkdir(parents=True, exist_ok=True)
    results: List[Tuple[str, int, float, float, float, Optional[dict]]] = []
    previews: List[Tuple[str, Image.Image, float]] = []
    violations: List[str] = []

    with zipfile.ZipFile(zip_path, "r") as zf:
        names = sorted(n for n in zf.namelist() if n.lower().endswith(".png"))
        for idx, entry in enumerate(names, start=1):
            tmpl_id = f"{category}_{idx:03d}"
            nice_name = f"{category.title()} {idx:03d}"
            with zf.open(entry) as f:
                im = Image.open(f)
                im.load()

            out_path = cat_dir / f"{tmpl_id}.json"
            if verify_only:
                if not out_path.is_file():
                    violations.append(f"missing template file: {out_path}")
                    continue
                tmpl = json.loads(out_path.read_text(encoding="utf-8"))
            else:
                tmpl = extract_template(im, tmpl_id, nice_name, category)
                out_path.write_text(json.dumps(tmpl, indent=2) + "\n", encoding="utf-8")

            pred_mask = render_mask_from_template(tmpl)
            recall, non_card_spill, card_iou = compute_fidelity_metrics(im, pred_mask)
            results.append((tmpl_id, len(tmpl["slots"]), card_iou, recall, non_card_spill, tmpl if tmpl_id in REGRESSION_SHADOW_TARGETS else None))
            if verify_only:
                violations.extend(validate_template_invariants(tmpl, recall, non_card_spill, card_iou))

            if verify_dir is not None:
                previews.append((tmpl_id, build_verify_preview(im, tmpl), card_iou))
            if not quiet:
                print(
                    f"{tmpl_id}: slots={len(tmpl['slots']):2d} iou={card_iou:.4f} "
                    f"recall={recall:.4f} non_card_spill={non_card_spill:.4f} tags={tmpl['tags']}"
                )

    if verify_dir is not None and previews:
        verify_dir.mkdir(parents=True, exist_ok=True)
        cols = 4
        pw, ph = previews[0][1].size
        rows = (len(previews) + cols - 1) // cols
        sheet = Image.new("RGB", (cols * (pw + 8), rows * (ph + 24)), (220, 220, 220))
        draw = ImageDraw.Draw(sheet)
        for i, (tid, pair, iou) in enumerate(previews):
            r, c = divmod(i, cols)
            x0, y0 = c * (pw + 8) + 4, r * (ph + 24) + 20
            sheet.paste(pair, (x0, y0))
            draw.text((x0, y0 - 16), f"{tid} (IoU={iou:.3f})", fill=(15, 23, 42))
        sheet.save(verify_dir / f"verify_{category}.png")

    return results, violations


def main() -> int:
    parser = argparse.ArgumentParser(description="Extract 96 CoverCraft templates from zip PNGs.")
    parser.add_argument("--desktop-zip", help="Path to desktop.zip (auto-discovered if omitted)")
    parser.add_argument("--mobile-zip", help="Path to mobile.zip (auto-discovered if omitted)")
    parser.add_argument(
        "--out-dir",
        default=str(Path(__file__).resolve().parent.parent / "internal" / "templates"),
        help="Output base directory for desktop/*.json and mobile/*.json",
    )
    parser.add_argument("--verify-dir", help="Optional directory to write side-by-side contact sheets")
    parser.add_argument("--verify", action="store_true", help="Verify existing templates against zip PNGs strictly")
    parser.add_argument("--quiet", action="store_true", help="Suppress per-template log lines")
    args = parser.parse_args()

    desktop_zip = find_zip(args.desktop_zip, "desktop.zip")
    mobile_zip = find_zip(args.mobile_zip, "mobile.zip")
    out_dir = Path(args.out_dir).resolve()
    verify_dir = Path(args.verify_dir).resolve() if args.verify_dir else None

    all_results: List[Tuple[str, int, float, float, float, Optional[dict]]] = []
    all_violations: List[str] = []
    for zpath, cat in [(desktop_zip, "desktop"), (mobile_zip, "mobile")]:
        res, viol = process_archive(zpath, cat, out_dir, verify_dir, args.quiet, verify_only=args.verify)
        all_results.extend(res)
        all_violations.extend(viol)

    min_iou = min(r[2] for r in all_results)
    avg_iou = sum(r[2] for r in all_results) / len(all_results)
    max_spill = max(r[4] for r in all_results)
    min_rec = min(r[3] for r in all_results)
    action = "Verified" if args.verify else "Extracted"
    print(f"\n{action} {len(all_results)} templates in {out_dir}")
    print(
        f"Fidelity summary: avg IoU={avg_iou:.4f}, min IoU={min_iou:.4f}, "
        f"min white_recall={min_rec:.4f}, max non_card_spill={max_spill:.4f}"
    )
    for tid, sc, iou, rec, spill, _ in sorted(all_results, key=lambda x: x[2])[:8]:
        print(f"  lowest IoU: {tid} slots={sc} iou={iou:.4f} recall={rec:.4f} non_card_spill={spill:.4f}")
    if args.verify:
        by_id = {r[0]: r for r in all_results}
        print("Regression target checks:")
        for tid in REGRESSION_SHADOW_TARGETS:
            row = by_id.get(tid)
            if row is None or row[5] is None:
                all_violations.append(f"missing regression target: {tid}")
                continue
            _, _, iou, rec, spill, tmpl = row
            slots = tmpl["slots"]
            max_z = max(s["zIndex"] for s in slots)
            heroes = [s for s in slots if s.get("hero") == 1]
            hero_desc = (
                f"{heroes[0]['id']}@z{heroes[0]['zIndex']}/{max_z} "
                f"shadow={heroes[0]['shadow'].get('preset', 'none')}"
                if len(heroes) == 1
                else f"heroes={len(heroes)}"
            )
            print(
                f"  target {tid}: iou={iou:.4f} recall={rec:.4f} spill={spill:.4f} "
                f"{hero_desc} tags={tmpl['tags']}"
            )
    if args.verify and all_violations:
        print(f"\nVerification FAILED ({len(all_violations)} violations):")
        for v in all_violations:
            print(f"  - {v}")
        return 1
    if args.verify:
        print("Verification PASSED: all 96 templates pass strict fidelity, regression target, and structural invariants.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
