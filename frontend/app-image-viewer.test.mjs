import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import vm from 'node:vm';

function createFakeElement(id, tag = 'div') {
    const classes = new Set();
    const attrs = new Map();
    const listeners = new Map();
    return {
        id,
        tagName: tag.toUpperCase(),
        style: {},
        disabled: false,
        src: '',
        alt: '',
        classList: {
            add: (...names) => names.forEach((n) => classes.add(n)),
            remove: (...names) => names.forEach((n) => classes.delete(n)),
            toggle: (name, force) => {
                if (force === undefined) {
                    if (classes.has(name)) {
                        classes.delete(name);
                        return false;
                    }
                    classes.add(name);
                    return true;
                }
                if (force) classes.add(name);
                else classes.delete(name);
                return !!force;
            },
            contains: (name) => classes.has(name)
        },
        setAttribute: (k, v) => attrs.set(k, String(v)),
        getAttribute: (k) => attrs.get(k) ?? null,
        removeAttribute: (k) => {
            attrs.delete(k);
            if (k === 'src') {
                // mirror DOM behavior
            }
        },
        addEventListener: (type, fn) => {
            if (!listeners.has(type)) listeners.set(type, []);
            listeners.get(type).push(fn);
        },
        dispatch: (type, evt = {}) => {
            for (const fn of listeners.get(type) || []) {
                fn(evt);
            }
        },
        focus: () => {}
    };
}

function loadImageViewer() {
    const elements = new Map([
        ['image-viewer-modal', createFakeElement('image-viewer-modal')],
        ['image-viewer-stage', createFakeElement('image-viewer-stage')],
        ['image-viewer-img', createFakeElement('image-viewer-img', 'img')],
        ['image-viewer-close', createFakeElement('image-viewer-close', 'button')],
        ['image-viewer-prev', createFakeElement('image-viewer-prev', 'button')],
        ['image-viewer-next', createFakeElement('image-viewer-next', 'button')],
        ['image-viewer-zoom-out', createFakeElement('image-viewer-zoom-out', 'button')],
        ['image-viewer-zoom-in', createFakeElement('image-viewer-zoom-in', 'button')],
        ['image-viewer-fit', createFakeElement('image-viewer-fit', 'button')]
    ]);
    const docListeners = new Map();
    const document = {
        readyState: 'complete',
        getElementById: (id) => elements.get(id) || null,
        addEventListener: (type, fn) => {
            if (!docListeners.has(type)) docListeners.set(type, []);
            docListeners.get(type).push(fn);
        },
        dispatch: (type, evt = {}) => {
            for (const fn of docListeners.get(type) || []) {
                fn(evt);
            }
        }
    };
    const sandbox = {
        window: {},
        document,
        Element: function Element() {}
    };
    sandbox.window = sandbox;
    const code = fs.readFileSync(new URL('./app-image-viewer.js', import.meta.url), 'utf8');
    vm.runInNewContext(code, sandbox, { filename: 'app-image-viewer.js' });
    return { viewer: sandbox.DKSTImageViewer, elements, document };
}

test('stepZoom steps through zoom levels and clamps bounds', () => {
    const { viewer } = loadImageViewer();
    assert.equal(viewer.stepZoom(1, 1), 1.25);
    assert.equal(viewer.stepZoom(1.25, 1), 1.5);
    assert.equal(viewer.stepZoom(5, 1), 5);
    assert.equal(viewer.stepZoom(1, -1), 0.75);
    assert.equal(viewer.stepZoom(0.25, -1), 0.25);
});

test('image viewer supports open, prev, next, zoom in/out, fit, and close', () => {
    const { viewer, elements } = loadImageViewer();
    const items = [
        { src: '/api/chat-media/a.png', alt: 'First' },
        { src: '/api/chat-media/b.png', alt: 'Second' },
        { src: '/api/chat-media/c.png', alt: 'Third' }
    ];

    assert.equal(viewer.open(items, 1), true);
    assert.equal(viewer.isOpen(), true);
    assert.equal(elements.get('image-viewer-modal').classList.contains('active'), true);
    assert.equal(elements.get('image-viewer-img').src, '/api/chat-media/b.png');
    assert.equal(elements.get('image-viewer-prev').disabled, false);
    assert.equal(elements.get('image-viewer-next').disabled, false);

    assert.equal(viewer.prev(), true);
    assert.equal(elements.get('image-viewer-img').src, '/api/chat-media/a.png');
    assert.equal(elements.get('image-viewer-prev').disabled, true);

    assert.equal(viewer.next(), true);
    assert.equal(viewer.next(), true);
    assert.equal(elements.get('image-viewer-img').src, '/api/chat-media/c.png');
    assert.equal(elements.get('image-viewer-next').disabled, true);

    viewer.zoomIn();
    assert.equal(viewer.getState().scale, 1.25);
    viewer.zoomIn();
    assert.equal(viewer.getState().scale, 1.5);
    viewer.zoomOut();
    assert.equal(viewer.getState().scale, 1.25);

    viewer.fit();
    assert.equal(viewer.getState().scale, 1);
    assert.equal(viewer.getState().tx, 0);
    assert.equal(viewer.getState().ty, 0);

    assert.equal(viewer.close(), true);
    assert.equal(viewer.isOpen(), false);
    assert.equal(elements.get('image-viewer-modal').classList.contains('active'), false);
});

test('keyboard shortcuts navigate, zoom, fit, and close when viewer is open', () => {
    const { viewer, document } = loadImageViewer();
    viewer.open([
        { src: '/api/chat-media/1.png', alt: 'One' },
        { src: '/api/chat-media/2.png', alt: 'Two' }
    ], 0);

    document.dispatch('keydown', { key: 'ArrowRight', preventDefault() {} });
    assert.equal(viewer.getState().index, 1);

    document.dispatch('keydown', { key: '+', preventDefault() {} });
    assert.equal(viewer.getState().scale, 1.25);

    document.dispatch('keydown', { key: '0', preventDefault() {} });
    assert.equal(viewer.getState().scale, 1);

    document.dispatch('keydown', { key: 'Escape', preventDefault() {} });
    assert.equal(viewer.isOpen(), false);
});
