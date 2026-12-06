/*
 * Created by DINKIssTyle on 2026.
 * Copyright (C) 2026 DINKI'ssTyle. All rights reserved.
 */

(function attachDKSTChatExport(global) {
    const EXPORT_WIDTH = 820;
    const EXPORT_PADDING = 32;
    const MAX_CANVAS_AREA = 12_000_000; // Safe ceiling for iOS/macOS Safari Canvas
    const MAX_WEBP_DIMENSION = 16_000;  // WebP spec limit is 16,383 px
    const MAX_JPEG_DIMENSION = 60_000;  // JPEG spec limit is 65,535 px

    const FORMAT_META = {
        markdown: { ext: 'md', mime: 'text/markdown;charset=utf-8', isImage: false },
        png: { ext: 'png', mime: 'image/png', quality: undefined, isImage: true },
        jpeg: { ext: 'jpg', mime: 'image/jpeg', quality: 0.92, isImage: true },
        webp: { ext: 'webp', mime: 'image/webp', quality: 0.90, isImage: true }
    };

    function normalizeExportFormat(format) {
        const key = String(format || '').trim().toLowerCase();
        if (key === 'md' || key === 'markdown') return 'markdown';
        if (key === 'jpg' || key === 'jpeg') return 'jpeg';
        if (key === 'webp') return 'webp';
        if (key === 'png') return 'png';
        return 'markdown';
    }

    function pad2(n) {
        return String(n).padStart(2, '0');
    }

    function formatExportTimestamp(date = new Date()) {
        const d = date instanceof Date && !Number.isNaN(date.getTime()) ? date : new Date();
        return `${d.getFullYear()}-${pad2(d.getMonth() + 1)}-${pad2(d.getDate())} ${pad2(d.getHours())}:${pad2(d.getMinutes())}`;
    }

    function buildExportFilename(format, pageIndex = 0, totalPages = 1, date = new Date()) {
        const normalized = normalizeExportFormat(format);
        const meta = FORMAT_META[normalized] || FORMAT_META.markdown;
        const d = date instanceof Date && !Number.isNaN(date.getTime()) ? date : new Date();
        const stamp = `${d.getFullYear()}${pad2(d.getMonth() + 1)}${pad2(d.getDate())}-${pad2(d.getHours())}${pad2(d.getMinutes())}${pad2(d.getSeconds())}`;
        const pageSuffix = totalPages > 1 ? `-p${pageIndex + 1}` : '';
        return `dkst-chat-${stamp}${pageSuffix}.${meta.ext}`;
    }

    function extractThinkingBlocks(content) {
        const raw = String(content || '');
        const thoughts = [];
        const withoutThink = raw.replace(/<think>([\s\S]*?)(?:<\/think>|$)/gi, (_, inner) => {
            const cleaned = String(inner || '').trim();
            if (cleaned) thoughts.push(cleaned);
            return '';
        });
        const withoutGemmaChannel = withoutThink.replace(/<\|channel>\s*thought\b([\s\S]*?)(?:<channel\|>|$)/gi, (_, inner) => {
            const cleaned = String(inner || '').trim();
            if (cleaned) thoughts.push(cleaned);
            return '';
        });
        return {
            body: withoutGemmaChannel.trim(),
            thoughts
        };
    }

    function filterExportableMessages(messages) {
        if (!Array.isArray(messages)) return [];
        return messages.filter((msg) => {
            if (!msg || typeof msg !== 'object') return false;
            const role = String(msg.role || '').trim().toLowerCase();
            if (role !== 'user' && role !== 'assistant') return false;
            const hasText = String(msg.content || '').trim().length > 0;
            const hasImage = Boolean(msg.image) || (Array.isArray(msg.attachments) && msg.attachments.length > 0);
            return hasText || hasImage;
        });
    }

    function serializeChatToMarkdown(messages, options = {}) {
        const {
            includeHeader = true,
            includeReasoning = false,
            modelName = '',
            language = 'ko',
            exportedAt = new Date()
        } = options;

        const isKo = String(language || 'ko').toLowerCase().startsWith('ko');
        const exportable = filterExportableMessages(messages);
        if (exportable.length === 0) return '';

        const lines = [];
        if (includeHeader) {
            const turnCount = exportable.filter((m) => m.role === 'user').length;
            lines.push('# DKST LLM Chat');
            lines.push('');
            if (modelName) {
                lines.push(`- **${isKo ? '모델' : 'Model'}**: ${String(modelName).trim()}`);
            }
            lines.push(`- **${isKo ? '내보낸 시각' : 'Exported'}**: ${formatExportTimestamp(exportedAt)}`);
            lines.push(`- **${isKo ? '대화 수' : 'Messages'}**: ${exportable.length} (${turnCount} ${isKo ? '턴' : 'turns'})`);
            lines.push('');
            lines.push('---');
            lines.push('');
        }

        exportable.forEach((msg, index) => {
            const isUser = msg.role === 'user';
            const roleHeading = isUser ? '## User' : '## Assistant';
            lines.push(roleHeading);
            lines.push('');

            if (isUser) {
                const text = String(msg.content || '').trim();
                if (text) {
                    lines.push(text);
                }
                if (msg.image) {
                    if (text) lines.push('');
                    lines.push(`*[${isKo ? '첨부 이미지' : 'Attached image'}]*`);
                } else if (Array.isArray(msg.attachments) && msg.attachments.length > 0) {
                    if (text) lines.push('');
                    lines.push(`*[${isKo ? '첨부 파일' : 'Attachments'}: ${msg.attachments.length}]*`);
                }
            } else {
                const { body, thoughts } = extractThinkingBlocks(msg.content || '');
                const explicitReasoning = String(msg.reasoning || msg.reasoning_content || '').trim();
                const allThoughts = [...thoughts];
                if (explicitReasoning && !allThoughts.includes(explicitReasoning)) {
                    allThoughts.unshift(explicitReasoning);
                }

                if (includeReasoning && allThoughts.length > 0) {
                    lines.push(`<details>`);
                    lines.push(`<summary>${isKo ? '생각 과정' : 'Thinking process'}</summary>`);
                    lines.push('');
                    lines.push(allThoughts.join('\n\n'));
                    lines.push('');
                    lines.push('</details>');
                    lines.push('');
                }
                if (body) {
                    lines.push(body);
                }
            }

            if (index < exportable.length - 1) {
                lines.push('');
                lines.push('---');
                lines.push('');
            }
        });

        return lines.join('\n').trim() + '\n';
    }

    function computeMaxPageCssHeight(format, width = EXPORT_WIDTH, scale = 2) {
        const normalized = normalizeExportFormat(format);
        const safeScale = Math.max(1, Number(scale) || 1);
        const safeWidth = Math.max(320, Number(width) || EXPORT_WIDTH);
        const byArea = Math.floor(MAX_CANVAS_AREA / (safeWidth * safeScale * safeScale));
        let byFormat = 32_000;
        if (normalized === 'webp') {
            byFormat = Math.floor(MAX_WEBP_DIMENSION / safeScale);
        } else if (normalized === 'jpeg') {
            byFormat = Math.floor(MAX_JPEG_DIMENSION / safeScale);
        }
        return Math.max(1200, Math.min(byArea, byFormat));
    }

    // Partitions message heights into pages without cutting individual messages when possible.
    function partitionMessageHeights(heights, maxPageHeight, overheadHeight = 140) {
        if (!Array.isArray(heights) || heights.length === 0) return [];
        const usable = Math.max(400, (Number(maxPageHeight) || 4000) - Math.max(0, Number(overheadHeight) || 0));
        const pages = [];
        let current = [];
        let currentHeight = 0;

        heights.forEach((rawH, index) => {
            const h = Math.max(24, Math.ceil(Number(rawH) || 0));
            if (current.length > 0 && currentHeight + h > usable) {
                pages.push(current);
                current = [index];
                currentHeight = h;
            } else {
                current.push(index);
                currentHeight += h;
            }
        });
        if (current.length > 0) {
            pages.push(current);
        }
        return pages;
    }

    function collectInlineStyles() {
        const doc = global.document;
        if (!doc || !doc.styleSheets) return '';
        const rules = [];
        for (const sheet of Array.from(doc.styleSheets)) {
            try {
                if (!sheet.cssRules) continue;
                for (const rule of Array.from(sheet.cssRules)) {
                    const text = rule.cssText || '';
                    // Skip @font-face rules with relative URLs to prevent Safari foreignObject load stalls.
                    if (text.startsWith('@font-face')) continue;
                    rules.push(text);
                }
            } catch (_) {
                // Ignore cross-origin stylesheets
            }
        }
        return rules.join('\n');
    }

    async function convertImageToDataURL(imgEl) {
        const src = String(imgEl.getAttribute('src') || imgEl.currentSrc || '').trim();
        if (!src || src.startsWith('data:')) return;
        try {
            const response = await global.fetch(src, { credentials: 'include' });
            if (!response.ok) return;
            const blob = await response.blob();
            const dataUrl = await new Promise((resolve, reject) => {
                const reader = new global.FileReader();
                reader.onloadend = () => resolve(String(reader.result || ''));
                reader.onerror = () => reject(reader.error);
                reader.readAsDataURL(blob);
            });
            if (dataUrl) {
                imgEl.setAttribute('src', dataUrl);
            }
        } catch (_) {
            // Keep original or remove broken image gracefully
        }
    }

    function sanitizeMessageClone(node) {
        const clone = node.cloneNode(true);
        const stripSelectors = [
            '.message-actions',
            '.assistant-action-bar',
            '.reasoning-status',
            '.tool-status-card',
            '.skill-status-card',
            '.activity-shell',
            '.error-recovery-card',
            '.thinking-indicator',
            '.code-copy-btn',
            '.code-wrap-btn',
            '.message-action-btn',
            'button'
        ];
        clone.querySelectorAll(stripSelectors.join(',')).forEach((el) => el.remove());
        clone.querySelectorAll('[hidden]').forEach((el) => el.remove());
        return clone;
    }

    function resolveThemePalette(themeMode) {
        const doc = global.document;
        let resolved = themeMode;
        if (!resolved || resolved === 'current') {
            resolved = doc?.documentElement?.dataset?.theme === 'light' ? 'light' : 'dark';
        }
        const isLight = resolved === 'light';
        return {
            resolved,
            isLight,
            bg: isLight ? '#ffffff' : '#0f141c',
            cardBg: isLight ? '#f8fafc' : '#151c27',
            border: isLight ? '#e2e8f0' : '#253041',
            text: isLight ? '#1e293b' : '#e2e8f0',
            muted: isLight ? '#64748b' : '#94a3b8',
            userBubbleBg: isLight ? '#2563eb' : '#2563eb',
            userBubbleText: '#ffffff'
        };
    }

    function buildExportHeaderHTML(modelName, timestamp, pageLabel, palette) {
        const escapedModel = String(modelName || 'DKST LLM Chat')
            .replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;');
        const escapedTime = String(timestamp || '')
            .replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;');
        const pageBadge = pageLabel
            ? `<span style="font-size:12px;color:${palette.muted};font-weight:500;">${pageLabel}</span>`
            : '';
        return `
            <div class="dkst-export-header" style="display:flex;align-items:center;justify-content:space-between;gap:12px;padding-bottom:16px;margin-bottom:20px;border-bottom:1px solid ${palette.border};">
                <div>
                    <div style="font-size:15px;font-weight:700;color:${palette.text};letter-spacing:-0.01em;">${escapedModel}</div>
                    <div style="font-size:12px;color:${palette.muted};margin-top:2px;">${escapedTime}</div>
                </div>
                ${pageBadge}
            </div>
        `;
    }

    async function renderContainerToBlob(containerEl, width, height, scale, format, palette) {
        const normalized = normalizeExportFormat(format);
        const meta = FORMAT_META[normalized] || FORMAT_META.png;
        const inlineCSS = collectInlineStyles();
        const extraResetCSS = `
            * { box-sizing: border-box; }
            body, .dkst-export-root {
                margin: 0;
                font-family: -apple-system, BlinkMacSystemFont, "Apple SD Gothic Neo", "Malgun Gothic", "Noto Sans KR", system-ui, sans-serif;
                background: ${palette.bg};
                color: ${palette.text};
                -webkit-font-smoothing: antialiased;
            }
            .dkst-export-root #chat-messages {
                padding: 0 !important;
                margin: 0 !important;
                max-width: none !important;
                overflow: visible !important;
                height: auto !important;
            }
            .dkst-export-root .message {
                animation: none !important;
                transition: none !important;
            }
        `;

        const serializer = new global.XMLSerializer();
        const xhtml = serializer.serializeToString(containerEl);
        const svgMarkup = `<svg xmlns="http://www.w3.org/2000/svg" width="${width}" height="${height}" viewBox="0 0 ${width} ${height}">
            <foreignObject width="100%" height="100%" x="0" y="0">
                <div xmlns="http://www.w3.org/1999/xhtml" data-theme="${palette.resolved}" style="width:${width}px;min-height:${height}px;background:${palette.bg};color:${palette.text};">
                    <style>${inlineCSS}\n${extraResetCSS}</style>
                    ${xhtml}
                </div>
            </foreignObject>
        </svg>`;

        const svgBlob = new global.Blob([svgMarkup], { type: 'image/svg+xml;charset=utf-8' });
        const svgUrl = global.URL.createObjectURL(svgBlob);
        try {
            const img = await new Promise((resolve, reject) => {
                const image = new global.Image();
                image.decoding = 'async';
                image.onload = () => resolve(image);
                image.onerror = (err) => reject(err || new Error('SVG foreignObject render failed'));
                image.src = svgUrl;
            });

            const canvas = global.document.createElement('canvas');
            canvas.width = Math.round(width * scale);
            canvas.height = Math.round(height * scale);
            const ctx = canvas.getContext('2d');
            if (!ctx) throw new Error('Canvas 2D context unavailable');

            ctx.fillStyle = palette.bg;
            ctx.fillRect(0, 0, canvas.width, canvas.height);
            ctx.scale(scale, scale);
            ctx.drawImage(img, 0, 0, width, height);

            const blob = await new Promise((resolve) => {
                canvas.toBlob((result) => resolve(result), meta.mime, meta.quality);
            });
            if (!blob) {
                // Fallback to PNG if browser does not support WebP encoding
                const pngBlob = await new Promise((resolve) => {
                    canvas.toBlob((result) => resolve(result), 'image/png');
                });
                if (!pngBlob) throw new Error('Canvas toBlob returned null');
                return { blob: pngBlob, actualFormat: 'png' };
            }
            return { blob, actualFormat: normalized };
        } finally {
            global.URL.revokeObjectURL(svgUrl);
        }
    }

    function wrapCanvasText(ctx, text, maxWidth) {
        const lines = [];
        for (const rawLine of String(text || '').split('\n')) {
            if (!rawLine) {
                lines.push('');
                continue;
            }
            let current = '';
            for (const ch of Array.from(rawLine)) {
                const next = current + ch;
                if (ctx.measureText(next).width > maxWidth && current) {
                    lines.push(current);
                    current = ch;
                } else {
                    current = next;
                }
            }
            if (current) lines.push(current);
        }
        return lines;
    }

    async function renderMessagesToCanvasFallback(messages, options, palette) {
        const {
            format = 'png',
            scale = 2,
            includeHeader = true,
            modelName = '',
            exportedAt = new Date()
        } = options;
        const normalized = normalizeExportFormat(format);
        const meta = FORMAT_META[normalized] || FORMAT_META.png;
        const width = EXPORT_WIDTH;
        const innerWidth = width - EXPORT_PADDING * 2;

        const measureCanvas = global.document.createElement('canvas');
        const mctx = measureCanvas.getContext('2d');
        mctx.font = '15px -apple-system, BlinkMacSystemFont, "Apple SD Gothic Neo", "Noto Sans KR", sans-serif';

        const blocks = [];
        const exportable = filterExportableMessages(messages);
        for (const msg of exportable) {
            const rawText = msg.role === 'assistant'
                ? extractThinkingBlocks(msg.content || '').body
                : String(msg.content || '').trim();
            const wrapped = wrapCanvasText(mctx, rawText || '[Image]', innerWidth - 36);
            const height = 28 + wrapped.length * 22 + 24;
            blocks.push({ role: msg.role, lines: wrapped, height });
        }

        const maxPageH = computeMaxPageCssHeight(normalized, width, scale);
        const pageGroups = partitionMessageHeights(blocks.map((b) => b.height + 16), maxPageH, 120);
        const results = [];

        for (let p = 0; p < pageGroups.length; p++) {
            const group = pageGroups[p];
            let totalHeight = EXPORT_PADDING * 2 + (includeHeader ? 56 : 0);
            for (const idx of group) totalHeight += blocks[idx].height + 16;

            const canvas = global.document.createElement('canvas');
            canvas.width = Math.round(width * scale);
            canvas.height = Math.round(totalHeight * scale);
            const ctx = canvas.getContext('2d');
            ctx.scale(scale, scale);
            ctx.fillStyle = palette.bg;
            ctx.fillRect(0, 0, width, totalHeight);

            let y = EXPORT_PADDING;
            if (includeHeader) {
                ctx.fillStyle = palette.text;
                ctx.font = 'bold 16px -apple-system, BlinkMacSystemFont, "Apple SD Gothic Neo", sans-serif';
                ctx.fillText(String(modelName || 'DKST LLM Chat'), EXPORT_PADDING, y + 16);
                ctx.fillStyle = palette.muted;
                ctx.font = '12px -apple-system, BlinkMacSystemFont, "Apple SD Gothic Neo", sans-serif';
                const subtitle = pageGroups.length > 1
                    ? `${formatExportTimestamp(exportedAt)} · ${p + 1}/${pageGroups.length}`
                    : formatExportTimestamp(exportedAt);
                ctx.fillText(subtitle, EXPORT_PADDING, y + 34);
                ctx.strokeStyle = palette.border;
                ctx.beginPath();
                ctx.moveTo(EXPORT_PADDING, y + 46);
                ctx.lineTo(width - EXPORT_PADDING, y + 46);
                ctx.stroke();
                y += 60;
            }

            for (const idx of group) {
                const block = blocks[idx];
                const isUser = block.role === 'user';
                ctx.fillStyle = isUser ? palette.userBubbleBg : palette.cardBg;
                ctx.strokeStyle = isUser ? palette.userBubbleBg : palette.border;
                ctx.beginPath();
                if (typeof ctx.roundRect === 'function') {
                    ctx.roundRect(EXPORT_PADDING, y, innerWidth, block.height, 12);
                } else {
                    ctx.rect(EXPORT_PADDING, y, innerWidth, block.height);
                }
                ctx.fill();
                ctx.stroke();

                ctx.fillStyle = isUser ? 'rgba(255,255,255,0.82)' : palette.muted;
                ctx.font = 'bold 11px -apple-system, BlinkMacSystemFont, sans-serif';
                ctx.fillText(isUser ? 'YOU' : 'ASSISTANT', EXPORT_PADDING + 18, y + 20);

                ctx.fillStyle = isUser ? palette.userBubbleText : palette.text;
                ctx.font = '15px -apple-system, BlinkMacSystemFont, "Apple SD Gothic Neo", "Noto Sans KR", sans-serif';
                block.lines.forEach((line, lineIdx) => {
                    ctx.fillText(line, EXPORT_PADDING + 18, y + 42 + lineIdx * 22);
                });
                y += block.height + 16;
            }

            const blob = await new Promise((resolve) => canvas.toBlob(resolve, meta.mime, meta.quality));
            const finalBlob = blob || await new Promise((resolve) => canvas.toBlob(resolve, 'image/png'));
            results.push({
                blob: finalBlob,
                filename: buildExportFilename(blob ? normalized : 'png', p, pageGroups.length, exportedAt),
                format: blob ? normalized : 'png'
            });
        }
        return results;
    }

    async function renderChatToImageBlobs(options = {}) {
        const {
            chatMessagesEl,
            messages = [],
            format = 'png',
            theme = 'current',
            scale = 2,
            includeHeader = true,
            modelName = '',
            exportedAt = new Date()
        } = options;

        const normalized = normalizeExportFormat(format);
        const palette = resolveThemePalette(theme);
        const safeScale = scale === 1 ? 1 : 2;
        const doc = global.document;

        const messageNodes = chatMessagesEl
            ? Array.from(chatMessagesEl.querySelectorAll('.message:not(.has-startup-card):not(.system)'))
                .filter((el) => {
                    const text = String(el.textContent || '').trim();
                    return text.length > 0 || el.querySelector('img, svg');
                })
            : [];

        if (messageNodes.length === 0) {
            return renderMessagesToCanvasFallback(messages, options, palette);
        }

        // Measure heights in an offscreen sandbox matching export width
        const sandbox = doc.createElement('div');
        sandbox.setAttribute('data-theme', palette.resolved);
        sandbox.style.cssText = `position:fixed;left:-99999px;top:0;width:${EXPORT_WIDTH}px;padding:${EXPORT_PADDING}px;background:${palette.bg};color:${palette.text};pointer-events:none;z-index:-1;`;
        doc.body.appendChild(sandbox);

        try {
            const clones = [];
            for (const node of messageNodes) {
                const clone = sanitizeMessageClone(node);
                const imgs = Array.from(clone.querySelectorAll('img'));
                await Promise.all(imgs.map((imgEl) => convertImageToDataURL(imgEl)));
                clones.push(clone);
            }

            const measureList = doc.createElement('div');
            measureList.id = 'chat-messages';
            measureList.style.cssText = 'padding:0;margin:0;max-width:none;overflow:visible;';
            clones.forEach((c) => measureList.appendChild(c));
            sandbox.appendChild(measureList);

            const heights = clones.map((c) => Math.ceil(c.getBoundingClientRect().height) + 16);
            const maxPageHeight = computeMaxPageCssHeight(normalized, EXPORT_WIDTH, safeScale);
            const pageGroups = partitionMessageHeights(heights, maxPageHeight, includeHeader ? 160 : 80);

            const results = [];
            const timestamp = formatExportTimestamp(exportedAt);
            for (let pageIndex = 0; pageIndex < pageGroups.length; pageIndex++) {
                const group = pageGroups[pageIndex];
                const pageRoot = doc.createElement('div');
                pageRoot.className = 'dkst-export-root';
                pageRoot.setAttribute('data-theme', palette.resolved);
                pageRoot.style.cssText = `width:${EXPORT_WIDTH}px;padding:${EXPORT_PADDING}px;background:${palette.bg};color:${palette.text};`;

                if (includeHeader) {
                    const pageLabel = pageGroups.length > 1 ? `${pageIndex + 1} / ${pageGroups.length}` : '';
                    const headerWrap = doc.createElement('div');
                    headerWrap.innerHTML = buildExportHeaderHTML(modelName, timestamp, pageLabel, palette);
                    pageRoot.appendChild(headerWrap.firstElementChild);
                }

                const pageList = doc.createElement('div');
                pageList.id = 'chat-messages';
                pageList.style.cssText = 'padding:0;margin:0;max-width:none;overflow:visible;display:flex;flex-direction:column;gap:16px;';
                group.forEach((idx) => pageList.appendChild(clones[idx]));
                pageRoot.appendChild(pageList);

                sandbox.innerHTML = '';
                sandbox.appendChild(pageRoot);
                const measuredHeight = Math.max(180, Math.ceil(pageRoot.getBoundingClientRect().height));

                const { blob, actualFormat } = await renderContainerToBlob(
                    pageRoot,
                    EXPORT_WIDTH,
                    measuredHeight,
                    safeScale,
                    normalized,
                    palette
                );
                results.push({
                    blob,
                    filename: buildExportFilename(actualFormat, pageIndex, pageGroups.length, exportedAt),
                    format: actualFormat
                });
            }
            return results;
        } catch (error) {
            console.warn('[Export] DOM-to-image capture failed, using Canvas 2D fallback:', error);
            return renderMessagesToCanvasFallback(messages, options, palette);
        } finally {
            sandbox.remove();
        }
    }

    function triggerBlobDownload(blob, filename) {
        const doc = global.document;
        const url = global.URL.createObjectURL(blob);
        const link = doc.createElement('a');
        link.href = url;
        link.download = filename;
        link.rel = 'noopener';
        doc.body.appendChild(link);
        link.click();
        link.remove();
        setTimeout(() => global.URL.revokeObjectURL(url), 1500);
    }

    async function copyTextToClipboard(text) {
        if (global.navigator?.clipboard?.writeText) {
            await global.navigator.clipboard.writeText(text);
            return true;
        }
        return false;
    }

    async function copyImageBlobToClipboard(blob) {
        if (typeof global.ClipboardItem !== 'undefined' && global.navigator?.clipboard?.write) {
            // Clipboard API reliably supports image/png across browsers
            const pngBlob = blob.type === 'image/png' ? blob : await convertBlobToPNG(blob);
            await global.navigator.clipboard.write([new global.ClipboardItem({ 'image/png': pngBlob })]);
            return true;
        }
        return false;
    }

    async function convertBlobToPNG(blob) {
        const url = global.URL.createObjectURL(blob);
        try {
            const img = await new Promise((resolve, reject) => {
                const image = new global.Image();
                image.onload = () => resolve(image);
                image.onerror = reject;
                image.src = url;
            });
            const canvas = global.document.createElement('canvas');
            canvas.width = img.naturalWidth || img.width;
            canvas.height = img.naturalHeight || img.height;
            const ctx = canvas.getContext('2d');
            ctx.drawImage(img, 0, 0);
            return await new Promise((resolve) => canvas.toBlob(resolve, 'image/png'));
        } finally {
            global.URL.revokeObjectURL(url);
        }
    }

    global.DKSTChatExport = {
        EXPORT_WIDTH,
        normalizeExportFormat,
        formatExportTimestamp,
        buildExportFilename,
        extractThinkingBlocks,
        filterExportableMessages,
        serializeChatToMarkdown,
        computeMaxPageCssHeight,
        partitionMessageHeights,
        renderChatToImageBlobs,
        triggerBlobDownload,
        copyTextToClipboard,
        copyImageBlobToClipboard
    };
})(typeof window !== 'undefined' ? window : globalThis);
