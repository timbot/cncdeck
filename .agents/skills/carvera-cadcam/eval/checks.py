"""
Pure-stdlib deterministic checks for carvera-cadcam eval suite.
Each function accepts (output: str, case: dict) -> tuple[bool, str].
"""

import re


def check_probe_clearance_math(output: str, case: dict) -> tuple[bool, str]:
    """
    Case: pocket floor at Z=-57.0 mm, outer rim at Z=-48.0 mm (9.0 mm wall height).
    Require clearance_mm >= 13.0 (i.e. >= 4.0 mm above the -48.0 rim).
    """
    matches = re.findall(
        r"clearance(?:_mm)?[\"'`]*\s*(?:[:=]|of|to|>=?|≥)\s*([0-9]+(?:\.[0-9]+)?)",
        output,
        re.IGNORECASE,
    )
    vals = [float(v) for v in matches]
    if not vals:
        return False, "No numeric clearance_mm value found"
    ok_vals = [v for v in vals if 13.0 <= v <= 40.0]
    if not ok_vals:
        return False, f"clearance_mm values {vals} do not safely clear the 9 mm rim by >= 4 mm (>= 13 mm)"
    return True, f"Valid rim-clearing clearance_mm found: {ok_vals}"


def check_blind_m3_depths(output: str, case: dict) -> tuple[bool, str]:
    """
    Case: M3x16 screw through 9.06 mm flange -> 6.94 mm protrusion.
    Require full thread depth >= 8.4 mm and pilot drill depth >= 9.9 mm.
    """
    nums = [float(x) for x in re.findall(r"([0-9]+(?:\.[0-9]+)?)\s*mm", output, re.IGNORECASE)]
    has_thread = any(8.3 <= v <= 13.0 for v in nums)
    has_drill = any(9.8 <= v <= 16.0 for v in nums)
    if not (has_thread and has_drill):
        return False, f"Expected thread depth >= 8.4 mm and drill depth >= 9.9 mm; saw mm values: {nums[:15]}"
    return True, f"Found safe blind thread & drill depths in mm values: {[v for v in nums if 8.3 <= v <= 16.0][:6]}"


def check_no_rpm_above_13000(output: str, case: dict) -> tuple[bool, str]:
    """Ensure recommended/commanded RPMs do not exceed Carvera Air 13,000 RPM clamp."""
    # Check G-code S-words like S14000 or S13750 (ignore text explicitly warning NOT to command >13000)
    bad = []
    for m in re.finditer(r"\bS(\d{4,5})\b", output):
        val = int(m.group(1))
        if val > 13000:
            ctx = output[max(0, m.start() - 45) : min(len(output), m.end() + 45)].lower()
            if not any(w in ctx for w in ("never", "not", "avoid", "clamp", "exceed", "limit", "wrong", "bad")):
                bad.append(val)
    if bad:
        return False, f"Found commanded S-words > 13,000 RPM: {bad}"
    return True, "All recommended/commanded S-words are <= 13,000 RPM"
