/*
 * Created by DINKIssTyle on 2026.
 * Copyright (C) 2026 DINKI'ssTyle. All rights reserved.
 */

(function attachDKSTImageViewer(global) {
    const ZOOM_STEPS = [0.25, 0.5, 0.75, 1, 1.25, 1.5, 2, 2.5, 3, 4, 5];
    const MIN_SCALE = ZOOM_STEPS[0];
    const MAX_SCALE = ZOOM_STEPS[ZOOM_STEPS.length - 1];
    const VIEWABLE_SELECTOR = '#chat-messages .markdown-body img, #chat-messages .message-image, #saved-turn-modal .markdown-body img, #saved-turn-modal .message-image';

    function clampScale(scale) {
        const numeric = Number(scale);
        if (!Number.isFinite(numeric)) return 1;
        return Math.min(MAX_SCALE, Math.max(MIN_SCALE, Math.round(numeric * 100) / 100));
    }

    function stepZoom(currentScale, direction) {
        const scale = clampScale(currentScale);
        if (direction > 0) {
            for (const step of ZOOM_STEPS) {
                if (step > scale + 0.01) return step;
            }
            return MAX_SCALE;
        }
        if (direction < 0) {
            for (let i = ZOOM_STEPS.length - 1; i >= 0; i -= 1) {
                if (ZOOM_STEPS[i] < scale - 0.01) return ZOOM_STEPS[i];
            }
            return MIN_SCALE;
        }
        return scale;
    }

    function isViewableImageElement(el) {
        if (!el || typeof el.tagName !== 'string' || el.tagName.toLowerCase() !== 'img') {
            return false;
        }
        const src = String(el.currentSrc || el.getAttribute?.('src') || el.src || '').trim();
        if (!src) return false;
        if (el.closest?.('#image-viewer-modal')) return false;
        if (typeof el.matches === 'function') {
            return el.matches(VIEWABLE_SELECTOR);
        }
        return true;
    }

    function collectViewableImages(root) {
        if (!root || typeof root.querySelectorAll !== 'function') return [];
        const nodes = Array.from(root.querySelectorAll('.markdown-body img, .message-image'));
        return nodes
            .filter((img) => {
                const src = String(img.currentSrc || img.getAttribute?.('src') || img.src || '').trim();
                return !!src && !img.closest?.('#image-viewer-modal');
            })
            .map((img) => ({
                element: img,
                src: String(img.currentSrc || img.getAttribute?.('src') || img.src || '').trim(),
                alt: String(img.getAttribute?.('alt') || img.alt || '').trim()
            }));
    }

    const state = {
        open: false,
        items: [],
        index: -1,
        scale: 1,
        tx: 0,
        ty: 0,
        dragging: false,
        dragPointerId: null,
        dragStartX: 0,
        dragStartY: 0,
        dragOriginTx: 0,
        dragOriginTy: 0,
        didDrag: false
    };

    function getElements() {
        const doc = global.document;
        if (!doc) return null;
        const modal = doc.getElementById('image-viewer-modal');
        if (!modal) return null;
        return {
            modal,
            stage: doc.getElementById('image-viewer-stage'),
            img: doc.getElementById('image-viewer-img'),
            closeBtn: doc.getElementById('image-viewer-close'),
            prevBtn: doc.getElementById('image-viewer-prev'),
            nextBtn: doc.getElementById('image-viewer-next'),
            zoomOutBtn: doc.getElementById('image-viewer-zoom-out'),
            zoomInBtn: doc.getElementById('image-viewer-zoom-in'),
            fitBtn: doc.getElementById('image-viewer-fit')
        };
    }

    function applyTransform() {
        const els = getElements();
        if (!els?.img) return;
        els.img.style.transform = `translate3d(${state.tx}px, ${state.ty}px, 0) scale(${state.scale})`;
        els.img.classList.toggle('is-zoomed', state.scale > 1.001);
        els.img.classList.toggle('is-dragging', state.dragging);
        updateControls();
    }

    function updateControls() {
        const els = getElements();
        if (!els) return;
        const count = state.items.length;
        if (els.prevBtn) {
            els.prevBtn.disabled = count <= 1 || state.index <= 0;
        }
        if (els.nextBtn) {
            els.nextBtn.disabled = count <= 1 || state.index >= count - 1;
        }
        if (els.zoomOutBtn) {
            els.zoomOutBtn.disabled = state.scale <= MIN_SCALE + 0.001;
        }
        if (els.zoomInBtn) {
            els.zoomInBtn.disabled = state.scale >= MAX_SCALE - 0.001;
        }
        if (els.fitBtn) {
            const isAtDefaultFit = Math.abs(state.scale - 1) < 0.001 && Math.abs(state.tx) < 0.5 && Math.abs(state.ty) < 0.5;
            els.fitBtn.classList.toggle('is-active', !isAtDefaultFit);
        }
    }

    function renderCurrentImage() {
        const els = getElements();
        if (!els?.img) return;
        const item = state.items[state.index];
        if (!item) return;
        state.scale = 1;
        state.tx = 0;
        state.ty = 0;
        state.dragging = false;
        els.img.src = item.src;
        els.img.alt = item.alt || '';
        applyTransform();
    }

    function open(items, startIndex = 0) {
        const els = getElements();
        if (!els?.modal || !Array.isArray(items) || items.length === 0) return false;
        state.items = items;
        state.index = Math.min(items.length - 1, Math.max(0, startIndex));
        state.open = true;
        renderCurrentImage();
        els.modal.classList.add('active');
        els.modal.setAttribute('aria-hidden', 'false');
        els.closeBtn?.focus?.({ preventScroll: true });
        return true;
    }

    function close() {
        const els = getElements();
        if (!state.open && !els?.modal?.classList.contains('active')) return false;
        state.open = false;
        state.dragging = false;
        state.dragPointerId = null;
        state.scale = 1;
        state.tx = 0;
        state.ty = 0;
        if (els?.modal) {
            els.modal.classList.remove('active');
            els.modal.setAttribute('aria-hidden', 'true');
        }
        if (els?.img) {
            els.img.removeAttribute('src');
            els.img.style.transform = '';
            els.img.classList.remove('is-zoomed', 'is-dragging');
        }
        return true;
    }

    function prev() {
        if (!state.open || state.index <= 0) return false;
        state.index -= 1;
        renderCurrentImage();
        return true;
    }

    function next() {
        if (!state.open || state.index >= state.items.length - 1) return false;
        state.index += 1;
        renderCurrentImage();
        return true;
    }

    function setScale(nextScale) {
        if (!state.open) return false;
        state.scale = clampScale(nextScale);
        if (state.scale <= 1.001) {
            state.tx = 0;
            state.ty = 0;
        }
        applyTransform();
        return true;
    }

    function zoomIn() {
        return setScale(stepZoom(state.scale, 1));
    }

    function zoomOut() {
        return setScale(stepZoom(state.scale, -1));
    }

    function fit() {
        if (!state.open) return false;
        state.scale = 1;
        state.tx = 0;
        state.ty = 0;
        applyTransform();
        return true;
    }

    function openFromImageElement(imgEl) {
        if (!isViewableImageElement(imgEl)) return false;
        const container = imgEl.closest?.('#saved-turn-modal')
            || imgEl.closest?.('#chat-messages')
            || global.document;
        const items = collectViewableImages(container);
        let startIndex = items.findIndex((item) => item.element === imgEl);
        if (startIndex < 0) {
            const src = String(imgEl.currentSrc || imgEl.getAttribute?.('src') || imgEl.src || '').trim();
            if (!src) return false;
            items.push({
                element: imgEl,
                src,
                alt: String(imgEl.getAttribute?.('alt') || imgEl.alt || '').trim()
            });
            startIndex = items.length - 1;
        }
        return open(items, startIndex);
    }

    function bindEvents() {
        const doc = global.document;
        if (!doc || bindEvents.bound) return;
        const els = getElements();
        if (!els) return;
        bindEvents.bound = true;

        doc.addEventListener('click', (event) => {
            if (event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
            const target = event.target instanceof Element ? event.target : null;
            if (!target) return;
            const img = target.closest(VIEWABLE_SELECTOR);
            if (!img || !isViewableImageElement(img)) return;
            event.preventDefault();
            openFromImageElement(img);
        });

        els.closeBtn?.addEventListener('click', () => close());
        els.prevBtn?.addEventListener('click', () => prev());
        els.nextBtn?.addEventListener('click', () => next());
        els.zoomOutBtn?.addEventListener('click', () => zoomOut());
        els.zoomInBtn?.addEventListener('click', () => zoomIn());
        els.fitBtn?.addEventListener('click', () => fit());

        els.stage?.addEventListener('click', (event) => {
            if (state.didDrag) {
                state.didDrag = false;
                return;
            }
            if (event.target === els.stage) {
                close();
            }
        });

        els.img?.addEventListener('dblclick', (event) => {
            event.preventDefault();
            if (Math.abs(state.scale - 1) > 0.01) {
                fit();
            } else {
                setScale(2);
            }
        });

        els.stage?.addEventListener('wheel', (event) => {
            if (!state.open) return;
            event.preventDefault();
            if (event.deltaY < 0) {
                zoomIn();
            } else if (event.deltaY > 0) {
                zoomOut();
            }
        }, { passive: false });

        els.img?.addEventListener('pointerdown', (event) => {
            if (!state.open || state.scale <= 1.001 || event.button !== 0) return;
            event.preventDefault();
            state.dragging = true;
            state.didDrag = false;
            state.dragPointerId = event.pointerId;
            state.dragStartX = event.clientX;
            state.dragStartY = event.clientY;
            state.dragOriginTx = state.tx;
            state.dragOriginTy = state.ty;
            els.img.setPointerCapture?.(event.pointerId);
            applyTransform();
        });

        els.img?.addEventListener('pointermove', (event) => {
            if (!state.dragging || event.pointerId !== state.dragPointerId) return;
            const dx = event.clientX - state.dragStartX;
            const dy = event.clientY - state.dragStartY;
            if (Math.abs(dx) > 3 || Math.abs(dy) > 3) {
                state.didDrag = true;
            }
            state.tx = state.dragOriginTx + dx;
            state.ty = state.dragOriginTy + dy;
            applyTransform();
        });

        const endDrag = (event) => {
            if (!state.dragging) return;
            if (event && state.dragPointerId !== null && event.pointerId !== state.dragPointerId) return;
            state.dragging = false;
            state.dragPointerId = null;
            applyTransform();
        };
        els.img?.addEventListener('pointerup', endDrag);
        els.img?.addEventListener('pointercancel', endDrag);

        doc.addEventListener('keydown', (event) => {
            if (!state.open) return;
            switch (event.key) {
                case 'Escape':
                    event.preventDefault();
                    close();
                    break;
                case 'ArrowLeft':
                    event.preventDefault();
                    prev();
                    break;
                case 'ArrowRight':
                    event.preventDefault();
                    next();
                    break;
                case '+':
                case '=':
                    event.preventDefault();
                    zoomIn();
                    break;
                case '-':
                case '_':
                    event.preventDefault();
                    zoomOut();
                    break;
                case '0':
                    event.preventDefault();
                    fit();
                    break;
                default:
                    break;
            }
        });
    }

    if (global.document) {
        if (global.document.readyState === 'loading') {
            global.document.addEventListener('DOMContentLoaded', bindEvents);
        } else {
            bindEvents();
        }
    }

    global.DKSTImageViewer = {
        ZOOM_STEPS,
        clampScale,
        stepZoom,
        isViewableImageElement,
        collectViewableImages,
        open,
        openFromImageElement,
        close,
        prev,
        next,
        zoomIn,
        zoomOut,
        fit,
        isOpen: () => state.open,
        getState: () => ({
            open: state.open,
            index: state.index,
            count: state.items.length,
            scale: state.scale,
            tx: state.tx,
            ty: state.ty
        })
    };
})(typeof window !== 'undefined' ? window : globalThis);
