#!/usr/bin/env python3
"""Build the tokensaver research + roadmap PDF from the markdown plan documents.

Run: python3 scripts/build_roadmap_pdf.py
Output: docs/tokensaver-roadmap.pdf
"""
from __future__ import annotations

import html
import re
from pathlib import Path

from reportlab.lib import colors
from reportlab.lib.enums import TA_LEFT
from reportlab.lib.pagesizes import A4
from reportlab.lib.styles import ParagraphStyle, getSampleStyleSheet
from reportlab.lib.units import mm
from reportlab.platypus import (
    BaseDocTemplate,
    Frame,
    KeepTogether,
    ListFlowable,
    ListItem,
    PageBreak,
    PageTemplate,
    Paragraph,
    Preformatted,
    Spacer,
    Table,
    TableStyle,
)

ROOT = Path(__file__).resolve().parent.parent
OUT = ROOT / "docs" / "tokensaver-roadmap.pdf"

ACCENT = colors.HexColor("#1F4E79")
ACCENT_LIGHT = colors.HexColor("#DCE6F1")
GREY = colors.HexColor("#F2F2F2")
DARK = colors.HexColor("#202020")
MUTED = colors.HexColor("#595959")
LINE = colors.HexColor("#BFBFBF")

styles = getSampleStyleSheet()
H1 = ParagraphStyle(
    "H1", parent=styles["Heading1"], fontName="Helvetica-Bold", fontSize=17,
    leading=21, textColor=ACCENT, spaceBefore=10, spaceAfter=8, alignment=TA_LEFT,
)
H2 = ParagraphStyle(
    "H2", parent=styles["Heading2"], fontName="Helvetica-Bold", fontSize=13,
    leading=16, textColor=ACCENT, spaceBefore=10, spaceAfter=5,
)
H3 = ParagraphStyle(
    "H3", parent=styles["Heading3"], fontName="Helvetica-Bold", fontSize=10.5,
    leading=13, textColor=DARK, spaceBefore=8, spaceAfter=3,
)
BODY = ParagraphStyle(
    "Body", parent=styles["BodyText"], fontName="Helvetica", fontSize=9.2,
    leading=13, textColor=DARK, spaceAfter=5,
)
SMALL = ParagraphStyle(
    "Small", parent=BODY, fontSize=8, leading=10.5, textColor=MUTED,
)
CELL = ParagraphStyle(
    "Cell", parent=BODY, fontSize=8, leading=10.4, spaceAfter=0,
)
CELL_B = ParagraphStyle(
    "CellB", parent=CELL, fontName="Helvetica-Bold",
)
CODE = ParagraphStyle(
    "Code", parent=BODY, fontName="Courier", fontSize=7.6, leading=9.6,
    leftIndent=6, rightIndent=6, spaceBefore=4, spaceAfter=6,
    backColor=GREY, borderPadding=5, textColor=DARK,
)
BULLET = ParagraphStyle(
    "Bullet", parent=BODY, leftIndent=12, bulletIndent=2, spaceAfter=2.5,
)


def inline(text: str) -> str:
    """Minimal markdown inline -> reportlab markup."""
    text = html.escape(text, quote=False)
    codes: list[str] = []

    def stash(match: re.Match[str]) -> str:
        codes.append(match.group(1))
        return f"\x00CODE{len(codes) - 1}\x00"

    text = re.sub(r"`([^`]+)`", stash, text)
    text = re.sub(r"\*\*([^*]+)\*\*", r"<b>\1</b>", text)
    text = re.sub(r"\*([^*]+)\*", r"<i>\1</i>", text)
    text = re.sub(
        r"\x00CODE(\d+)\x00",
        lambda m: f'<font face="Courier" size="7.8">{codes[int(m.group(1))]}</font>',
        text,
    )
    return text


def md_table(rows: list[list[str]], widths: list[float] | None) -> Table:
    header = [Paragraph(inline(c), CELL_B) for c in rows[0]]
    body = [[Paragraph(inline(c), CELL) for c in r] for r in rows[1:]]
    if widths is None:
        avail = A4[0] - 32 * mm
        widths = [avail / len(rows[0])] * len(rows[0])
    table = Table([header] + body, colWidths=widths, repeatRows=1, hAlign="LEFT")
    table.setStyle(
        TableStyle(
            [
                ("BACKGROUND", (0, 0), (-1, 0), ACCENT),
                ("TEXTCOLOR", (0, 0), (-1, 0), colors.white),
                ("GRID", (0, 0), (-1, -1), 0.4, LINE),
                ("VALIGN", (0, 0), (-1, -1), "TOP"),
                ("ROWBACKGROUNDS", (0, 1), (-1, -1), [colors.white, GREY]),
                ("LEFTPADDING", (0, 0), (-1, -1), 4),
                ("RIGHTPADDING", (0, 0), (-1, -1), 4),
                ("TOPPADDING", (0, 0), (-1, -1), 3),
                ("BOTTOMPADDING", (0, 0), (-1, -1), 3),
            ]
        )
    )
    return table


def parse_markdown(md: str) -> list:
    flow: list = []
    lines = md.splitlines()
    i = 0
    while i < len(lines):
        line = lines[i]

        if line.startswith("```"):
            lang = line[3:].strip()
            i += 1
            buf: list[str] = []
            while i < len(lines) and not lines[i].startswith("```"):
                buf.append(lines[i])
                i += 1
            i += 1
            label = ""
            if lang in {"mermaid", "text", ""} and buf and buf[0].startswith("flowchart"):
                flow.append(Paragraph(inline("Diagram (source form):"), H3))
            flow.append(Preformatted("\n".join(buf) or "(empty)", CODE))
            continue

        if line.startswith("|") and line.endswith("|") and i + 1 < len(lines) and re.match(r"^\|[\s:|-]+\|$", lines[i + 1]):
            header = [c.strip() for c in line.strip("|").split("|")]
            i += 2
            rows = []
            while i < len(lines) and lines[i].startswith("|") and lines[i].endswith("|"):
                cells = [c.strip() for c in lines[i].strip("|").split("|")]
                if len(cells) < len(header):
                    cells += [""] * (len(header) - len(cells))
                elif len(cells) > len(header):
                    cells = cells[: len(header) - 1] + [" | ".join(cells[len(header) - 1 :])]
                rows.append(cells)
                i += 1
            if rows:
                flow.append(md_table([header] + rows, None))
                flow.append(Spacer(1, 6))
                continue

        if line.startswith("### "):
            flow.append(Paragraph(inline(line[4:].strip()), H3))
            i += 1
            continue
        if line.startswith("## "):
            flow.append(Paragraph(inline(line[3:].strip()), H2))
            i += 1
            continue
        if line.startswith("# "):
            flow.append(Paragraph(inline(line[2:].strip()), H1))
            i += 1
            continue

        if re.match(r"^\s*[-*]\s+", line):
            items = []
            while i < len(lines) and re.match(r"^\s*[-*]\s+", lines[i]):
                items.append(ListItem(Paragraph(inline(re.sub(r"^\s*[-*]\s+", "", lines[i])), BULLET), leftIndent=10))
                i += 1
            flow.append(ListFlowable(items, bulletType="bullet", start="•", leftIndent=10))
            flow.append(Spacer(1, 3))
            continue

        if re.match(r"^\s*\d+\.\s+", line):
            items = []
            while i < len(lines) and re.match(r"^\s*\d+\.\s+", lines[i]):
                items.append(ListItem(Paragraph(inline(re.sub(r"^\s*\d+\.\s+", "", lines[i])), BULLET), leftIndent=10))
                i += 1
            flow.append(ListFlowable(items, bulletType="1", leftIndent=12))
            flow.append(Spacer(1, 3))
            continue

        if line.strip() == "":
            i += 1
            continue

        buf = [line]
        i += 1
        while i < len(lines) and lines[i].strip() and not lines[i].startswith(("|", "#", "```", "- ", "* ")) and not re.match(r"^\s*\d+\.\s+", lines[i]):
            buf.append(lines[i])
            i += 1
        flow.append(Paragraph(inline(" ".join(s.strip() for s in buf)), BODY))
    return flow


def title_page() -> list:
    return [
        Spacer(1, 45 * mm),
        Paragraph("TokenSaver", ParagraphStyle("T", fontName="Helvetica-Bold", fontSize=30, leading=34, textColor=ACCENT)),
        Spacer(1, 3 * mm),
        Paragraph(
            "Combined MCP client and server for token-efficient agent context",
            ParagraphStyle("ST", fontName="Helvetica", fontSize=14, leading=18, textColor=MUTED),
        ),
        Spacer(1, 10 * mm),
        Paragraph(
            "Research findings, architecture decision, implementation roadmap, and integration contract",
            ParagraphStyle("D", fontName="Helvetica", fontSize=11, leading=15, textColor=DARK),
        ),
        Spacer(1, 14 * mm),
        md_table(
            [
                ["Field", "Value"],
                ["Status", "Research and plan complete. Implementation not started — awaiting owner approval."],
                ["Sources studied", "Caveman (Apache-2.0 runtime) and RTK (Apache-2.0 CLI + BUSL-1.1 engine/proxy)"],
                ["Target artefact", "One Apache-2.0 Go project: tokensaver MCP server + MCP client + shared recovery core"],
                ["Framework decision", "No LangGraph / LangFlow / RAG runtime in the core path; pluggable recall provider instead"],
                ["First usable milestone", "M4 — client compresses a payload, server stores the original, client recovers it byte-exactly"],
                ["Evidence policy", "All local token figures are inferred; no published number without a committed run"],
            ],
            [38 * mm, A4[0] - 32 * mm - 38 * mm],
        ),
        Spacer(1, 12 * mm),
        Paragraph(
            "Prepared from source-level study of the two supplied repositories. Every architectural claim in this document points at a "
            "symbol or file in those trees; inferred conclusions are labelled as such.",
            SMALL,
        ),
        PageBreak(),
    ]


def page_decor(canvas, doc) -> None:
    canvas.saveState()
    w, h = A4
    canvas.setStrokeColor(LINE)
    canvas.setLineWidth(0.4)
    canvas.line(16 * mm, h - 14 * mm, w - 16 * mm, h - 14 * mm)
    canvas.line(16 * mm, 13 * mm, w - 16 * mm, 13 * mm)
    canvas.setFont("Helvetica", 7.5)
    canvas.setFillColor(MUTED)
    canvas.drawString(16 * mm, h - 12 * mm, "TokenSaver — MCP client/server roadmap")
    canvas.drawRightString(w - 16 * mm, h - 12 * mm, "Plan for owner approval")
    canvas.drawString(16 * mm, 9.5 * mm, "All token figures are inferred local estimates unless explicitly stated otherwise.")
    canvas.drawRightString(w - 16 * mm, 9.5 * mm, f"Page {doc.page}")
    canvas.restoreState()


def build() -> Path:
    docs = [
        ROOT / "docs" / "01-source-analysis.md",
        ROOT / "docs" / "02-architecture-decision.md",
        ROOT / "docs" / "03-roadmap.md",
        ROOT / "docs" / "04-integration-contract.md",
        ROOT / "docs" / "05-license-and-risk.md",
    ]

    story: list = []
    story.extend(title_page())

    for doc in docs:
        md = doc.read_text(encoding="utf-8")
        story.append(Paragraph(inline(doc.stem.replace("-", " ").title()), H1))
        flow = parse_markdown(md)
        # Drop the markdown's own H1 duplicate heading.
        if flow and isinstance(flow[0], Paragraph) and flow[0].text == doc.stem.replace("-", " ").title():
            flow = flow[1:]
        story.extend(flow)
        story.append(PageBreak())

    story.append(
        KeepTogether(
            [
                Paragraph("Approval gate", H1),
                Paragraph(
                    "This document is the complete study, plan, and roadmap. Nothing has been implemented. "
                    "Work begins only after the owner confirms the plan; the first milestone is M0 (baseline, licences, fixture corpus, project skeleton), "
                    "and the first usable vertical slice is M4.",
                    BODY,
                ),
                md_table(
                    [
                        ["Approval item", "Question"],
                        ["Language", "Go (single static binary), pure-Go by default with an optional cgo build for richer code compression?"],
                        ["Core scope", "Four MCP tools (compress, retrieve, filter, stats) in v1, with a Code-Mode-style meta-tool gateway deferred to v2?"],
                        ["Command execution", "Disabled by default in v1; enabled only behind an allowlist policy with a dedicated security review?"],
                        ["Optional RAG/CAG", "BM25 recall ships; vector and knowledge-graph providers stay behind an interface, opt-in, off the compression path?"],
                        ["Licence posture", "Apache-2.0 only: reuse Caveman Apache-2.0 code, port RTK Apache-2.0 CLI code, re-implement BUSL-1.1 patterns without copying them?"],
                    ],
                    [42 * mm, A4[0] - 32 * mm - 42 * mm],
                ),
            ]
        )
    )

    doc = BaseDocTemplate(
        str(OUT),
        pagesize=A4,
        leftMargin=16 * mm,
        rightMargin=16 * mm,
        topMargin=18 * mm,
        bottomMargin=16 * mm,
        title="TokenSaver — MCP client/server research and roadmap",
        author="Chief AI Engineer",
        subject="Architecture, roadmap, and integration contract for a combined MCP client/server built from Caveman and RTK",
    )
    frame = Frame(doc.leftMargin, doc.bottomMargin, doc.width, doc.height, id="body")
    doc.addPageTemplates([PageTemplate(id="all", frames=[frame], onPage=page_decor)])
    doc.build(story)
    return OUT


if __name__ == "__main__":
    path = build()
    print(f"wrote {path} ({path.stat().st_size} bytes)")
