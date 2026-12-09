import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import vm from 'node:vm';

const code = fs.readFileSync(new URL('./timer-ui.js', import.meta.url), 'utf8');
const sandbox = { window: {} };
sandbox.globalThis = sandbox.window;
vm.runInNewContext(code, sandbox);
const { describeRecurrence, timerMatchesDate } = sandbox.window.DKSTTimerUI;

test('describeRecurrence formats Korean and English labels', () => {
    assert.equal(describeRecurrence({ repeat_type: 'none' }, 'ko'), '반복 없음 (1회 후 삭제)');
    assert.equal(describeRecurrence({ repeat_type: 'daily', repeat_interval: 1 }, 'en'), 'Daily');
    assert.equal(describeRecurrence({ repeat_type: 'weekly', repeat_weekdays: [1, 3, 5] }, 'ko'), '매주 (월, 수, 금)');
    assert.equal(describeRecurrence({ repeat_type: 'interval', repeat_interval: 30 }, 'en'), 'Every 30 min');
});

test('timerMatchesDate respects weekly weekdays and start/end bounds', () => {
    const timer = {
        run_at: '2026-12-09T09:00:00+09:00',
        next_run_at: '2026-12-09T09:00:00+09:00',
        repeat_type: 'weekly',
        repeat_weekdays: [1, 3, 5],
        start_date: '2026-12-09',
        end_date: '2026-12-13'
    };
    assert.equal(timerMatchesDate(timer, '2026-12-09'), true);  // Wed
    assert.equal(timerMatchesDate(timer, '2026-12-10'), false); // Thu
    assert.equal(timerMatchesDate(timer, '2026-12-11'), true);  // Fri
    assert.equal(timerMatchesDate(timer, '2026-12-14'), false); // Past end_date
});
