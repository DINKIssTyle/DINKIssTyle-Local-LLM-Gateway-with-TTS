/*
 * Created by DINKIssTyle on 2026.
 * Copyright (C) 2026 DINKI'ssTyle. All rights reserved.
 */
(function (global) {
    'use strict';

    function pad2(n) {
        return String(n).padStart(2, '0');
    }

    function toLocalDatePart(isoStr) {
        if (!isoStr) return '';
        const d = new Date(isoStr);
        if (Number.isNaN(d.getTime())) return '';
        return `${d.getFullYear()}-${pad2(d.getMonth() + 1)}-${pad2(d.getDate())}`;
    }

    function toLocalTimePart(isoStr) {
        if (!isoStr) return '09:00';
        const d = new Date(isoStr);
        if (Number.isNaN(d.getTime())) return '09:00';
        return `${pad2(d.getHours())}:${pad2(d.getMinutes())}`;
    }

    function formatLocalDateTime(isoStr, lang) {
        if (!isoStr) return '-';
        const d = new Date(isoStr);
        if (Number.isNaN(d.getTime())) return isoStr;
        const ymd = `${d.getFullYear()}-${pad2(d.getMonth() + 1)}-${pad2(d.getDate())}`;
        const hm = `${pad2(d.getHours())}:${pad2(d.getMinutes())}`;
        const daysKo = ['일', '월', '화', '수', '목', '금', '토'];
        const daysEn = ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat'];
        const wd = lang === 'ko' ? daysKo[d.getDay()] : daysEn[d.getDay()];
        return `${ymd} (${wd}) ${hm}`;
    }

    function describeRecurrence(timer, lang) {
        const isKo = lang === 'ko';
        const rt = timer?.repeat_type || 'none';
        const interval = Math.max(1, Number(timer?.repeat_interval || 1));
        if (rt === 'none') return isKo ? '반복 없음 (1회 후 삭제)' : 'One-shot (auto-deletes)';
        if (rt === 'daily') return interval > 1 ? (isKo ? `${interval}일마다` : `Every ${interval} days`) : (isKo ? '매일' : 'Daily');
        if (rt === 'weekly') {
            const names = isKo ? ['일', '월', '화', '수', '목', '금', '토'] : ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat'];
            const days = Array.isArray(timer?.repeat_weekdays) && timer.repeat_weekdays.length
                ? timer.repeat_weekdays.map(d => names[d]).filter(Boolean).join(', ')
                : '';
            const prefix = interval > 1 ? (isKo ? `${interval}주마다` : `Every ${interval} weeks`) : (isKo ? '매주' : 'Weekly');
            return days ? `${prefix} (${days})` : prefix;
        }
        if (rt === 'monthly') return interval > 1 ? (isKo ? `${interval}개월마다` : `Every ${interval} months`) : (isKo ? '매월' : 'Monthly');
        if (rt === 'interval') return isKo ? `${interval}분마다` : `Every ${interval} min`;
        return rt;
    }

    function timerMatchesDate(timer, ymd) {
        if (!timer || !ymd) return false;
        const nextYmd = toLocalDatePart(timer.next_run_at || timer.run_at);
        if (nextYmd === ymd) return true;
        const rt = timer.repeat_type || 'none';
        if (rt === 'none') return false;
        if (timer.start_date && ymd < timer.start_date) return false;
        if (timer.end_date && ymd > timer.end_date) return false;
        const parts = ymd.split('-').map(Number);
        if (parts.length !== 3) return false;
        const dateObj = new Date(parts[0], parts[1] - 1, parts[2]);
        const anchorDate = new Date(timer.run_at || timer.next_run_at);
        if (Number.isNaN(anchorDate.getTime())) return false;
        const anchorYmd = toLocalDatePart(timer.run_at || timer.next_run_at);
        if (!timer.start_date && ymd < anchorYmd) return false;

        if (rt === 'daily' || rt === 'interval') return true;
        if (rt === 'weekly') {
            const days = Array.isArray(timer.repeat_weekdays) && timer.repeat_weekdays.length
                ? timer.repeat_weekdays
                : [anchorDate.getDay()];
            return days.includes(dateObj.getDay());
        }
        if (rt === 'monthly') {
            return dateObj.getDate() === anchorDate.getDate();
        }
        return false;
    }

    function mount(root, opts) {
        if (!root) return;
        const { userId, api, language = () => 'ko', modalEl, confirmDelete } = opts;
        root.disposeTimers?.();
        let active = true;
        let timers = [];
        let pushStatus = { subscription_count: 0 };
        let selectedDate = '';
        let editingId = null;
        let viewYear = new Date().getFullYear();
        let viewMonth = new Date().getMonth();

        const tr = (ko, en) => (language() === 'ko' ? ko : en);
        const el = (tag, text, cls) => {
            const node = document.createElement(tag);
            if (text) node.textContent = text;
            if (cls) node.className = cls;
            return node;
        };

        root.disposeTimers = () => {
            active = false;
            if (modalEl && modalEl.dataset.activeUserId === userId) {
                modalEl.style.display = 'none';
            }
        };

        async function fetchAll() {
            const [list, pStatus] = await Promise.all([
                api.GetUserTimers(userId).catch(() => []),
                api.GetUserPushStatus(userId).catch(() => ({ subscription_count: 0 }))
            ]);
            if (!active) return;
            timers = Array.isArray(list) ? list : [];
            pushStatus = pStatus || { subscription_count: 0 };
            renderSummary();
            if (modalEl && modalEl.style.display === 'flex' && modalEl.dataset.activeUserId === userId) {
                renderModalBody();
            }
        }

        function renderSummary() {
            root.replaceChildren();
            const heading = el('div', tr('타이머 / 스케줄', 'Timers & Schedules'));
            heading.style.cssText = 'font-weight:600;margin-bottom:8px;color:var(--text-color);display:flex;align-items:center;justify-content:space-between;';
            root.append(heading);

            const meta = el('div');
            meta.style.cssText = 'font-size:12px;color:var(--text-secondary);margin-bottom:10px;line-height:1.5;';
            const activeCount = timers.filter(t => t.enabled).length;
            meta.textContent = tr(
                `활성 스케줄 ${activeCount}건 · 연결된 PWA 웹 푸시 기기 ${pushStatus.subscription_count || 0}대`,
                `${activeCount} active schedule(s) · ${pushStatus.subscription_count || 0} PWA push device(s)`
            );
            root.append(meta);

            if (timers.length > 0) {
                const preview = el('div');
                preview.style.cssText = 'display:flex;flex-direction:column;gap:6px;margin-bottom:10px;';
                timers.slice(0, 3).forEach(t => {
                    const row = el('div');
                    row.style.cssText = 'font-size:12px;padding:6px 8px;border-radius:6px;background:rgba(255,255,255,0.04);border:1px solid var(--border-color);display:flex;justify-content:space-between;gap:8px;align-items:center;';
                    const left = el('span', t.title);
                    left.style.cssText = 'font-weight:500;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;';
                    const right = el('span', formatLocalDateTime(t.next_run_at, language()));
                    right.style.cssText = 'font-size:11px;color:var(--text-secondary);flex-shrink:0;';
                    row.append(left, right);
                    preview.append(row);
                });
                root.append(preview);
            }

            const openBtn = el('button', tr('스케줄 관리 (캘린더)', 'Manage Schedules (Calendar)'), 'btn btn-secondary');
            openBtn.type = 'button';
            openBtn.style.cssText = 'width:100%;display:flex;align-items:center;justify-content:center;gap:6px;';
            openBtn.onclick = () => openManagerModal();
            root.append(openBtn);
        }

        function openManagerModal() {
            if (!modalEl) return;
            modalEl.dataset.activeUserId = userId;
            editingId = null;
            selectedDate = '';
            const now = new Date();
            viewYear = now.getFullYear();
            viewMonth = now.getMonth();
            modalEl.style.display = 'flex';
            renderModalBody();
        }

        function renderModalBody() {
            if (!modalEl) return;
            const titleEl = modalEl.querySelector('#user-timers-modal-title');
            if (titleEl) {
                titleEl.textContent = tr(`스케줄 관리: ${userId}`, `Schedule Manager: ${userId}`);
            }
            const body = modalEl.querySelector('#user-timers-modal-body');
            if (!body) return;
            body.replaceChildren();

            const grid = el('div');
            grid.style.cssText = 'display:grid;grid-template-columns:260px 1fr;gap:16px;align-items:start;';

            // --- Left Column: Mini Calendar ---
            const calBox = el('div');
            calBox.style.cssText = 'background:rgba(255,255,255,0.03);border:1px solid var(--border-color);border-radius:10px;padding:12px;';

            const calNav = el('div');
            calNav.style.cssText = 'display:flex;align-items:center;justify-content:space-between;margin-bottom:10px;';
            const prevBtn = el('button', '‹', 'icon-btn');
            prevBtn.type = 'button';
            prevBtn.onclick = () => {
                viewMonth -= 1;
                if (viewMonth < 0) { viewMonth = 11; viewYear -= 1; }
                renderModalBody();
            };
            const monthLabel = el('div', tr(`${viewYear}년 ${viewMonth + 1}월`, `${viewYear}-${pad2(viewMonth + 1)}`));
            monthLabel.style.cssText = 'font-weight:600;font-size:13px;';
            const nextBtn = el('button', '›', 'icon-btn');
            nextBtn.type = 'button';
            nextBtn.onclick = () => {
                viewMonth += 1;
                if (viewMonth > 11) { viewMonth = 0; viewYear += 1; }
                renderModalBody();
            };
            calNav.append(prevBtn, monthLabel, nextBtn);
            calBox.append(calNav);

            const wdHeader = el('div');
            wdHeader.style.cssText = 'display:grid;grid-template-columns:repeat(7,1fr);text-align:center;font-size:11px;color:var(--text-secondary);margin-bottom:6px;';
            const wdNames = language() === 'ko' ? ['일', '월', '화', '수', '목', '금', '토'] : ['S', 'M', 'T', 'W', 'T', 'F', 'S'];
            wdNames.forEach(w => wdHeader.append(el('div', w)));
            calBox.append(wdHeader);

            const daysGrid = el('div');
            daysGrid.style.cssText = 'display:grid;grid-template-columns:repeat(7,1fr);gap:3px;';
            const firstDow = new Date(viewYear, viewMonth, 1).getDay();
            const daysInMonth = new Date(viewYear, viewMonth + 1, 0).getDate();
            const todayYmd = toLocalDatePart(new Date().toISOString());

            for (let i = 0; i < firstDow; i++) {
                daysGrid.append(el('div'));
            }
            for (let day = 1; day <= daysInMonth; day++) {
                const ymd = `${viewYear}-${pad2(viewMonth + 1)}-${pad2(day)}`;
                const hasTimer = timers.some(t => timerMatchesDate(t, ymd));
                const cell = el('button', String(day));
                cell.type = 'button';
                const isSelected = selectedDate === ymd;
                const isToday = todayYmd === ymd;
                cell.style.cssText = [
                    'position:relative;height:30px;border-radius:6px;border:1px solid ' + (isSelected ? 'var(--accent-color,#58a6ff)' : (isToday ? 'rgba(88,166,255,0.45)' : 'transparent')),
                    'background:' + (isSelected ? 'rgba(88,166,255,0.22)' : 'transparent'),
                    'color:var(--text-color);font-size:12px;cursor:pointer;display:flex;align-items:center;justify-content:center;flex-direction:column;'
                ].join(';');
                if (hasTimer) {
                    const dot = el('span');
                    dot.style.cssText = 'width:4px;height:4px;border-radius:50%;background:var(--accent-color,#58a6ff);position:absolute;bottom:2px;';
                    cell.append(dot);
                }
                cell.onclick = () => {
                    selectedDate = selectedDate === ymd ? '' : ymd;
                    renderModalBody();
                };
                daysGrid.append(cell);
            }
            calBox.append(daysGrid);

            const filterRow = el('div');
            filterRow.style.cssText = 'margin-top:10px;display:flex;justify-content:space-between;align-items:center;font-size:11px;color:var(--text-secondary);';
            filterRow.append(el('span', selectedDate ? tr(`선택: ${selectedDate}`, `Filter: ${selectedDate}`) : tr('전체 스케줄 표시 중', 'Showing all schedules')));
            if (selectedDate) {
                const clearBtn = el('button', tr('전체 보기', 'Show all'));
                clearBtn.type = 'button';
                clearBtn.style.cssText = 'background:none;border:none;color:var(--accent-color,#58a6ff);cursor:pointer;font-size:11px;padding:0;';
                clearBtn.onclick = () => { selectedDate = ''; renderModalBody(); };
                filterRow.append(clearBtn);
            }
            calBox.append(filterRow);

            const pushInfo = el('div');
            pushInfo.style.cssText = 'margin-top:12px;padding-top:10px;border-top:1px solid var(--border-color);font-size:11px;color:var(--text-secondary);line-height:1.5;';
            pushInfo.textContent = tr(
                `PWA 웹 푸시 구독 기기: ${pushStatus.subscription_count || 0}대\n(PWA 설정에서 알림을 켜면 기기가 연결됩니다.)`,
                `PWA Web Push devices: ${pushStatus.subscription_count || 0}\n(Enable notifications in PWA Settings.)`
            );
            calBox.append(pushInfo);

            // --- Right Column: Form + List ---
            const rightCol = el('div');
            rightCol.style.cssText = 'display:flex;flex-direction:column;gap:14px;';

            const editingTimer = editingId ? timers.find(t => t.id === editingId) : null;
            const formCard = el('div');
            formCard.style.cssText = 'background:rgba(255,255,255,0.03);border:1px solid var(--border-color);border-radius:10px;padding:12px;';

            const formTitle = el('div', editingTimer ? tr('스케줄 수정', 'Edit Schedule') : tr('새 스케줄 추가', 'Add New Schedule'));
            formTitle.style.cssText = 'font-weight:600;font-size:13px;margin-bottom:10px;';
            formCard.append(formTitle);

            const defaultDate = editingTimer
                ? toLocalDatePart(editingTimer.run_at || editingTimer.next_run_at)
                : (selectedDate || toLocalDatePart(new Date().toISOString()));
            const defaultTime = editingTimer
                ? toLocalTimePart(editingTimer.run_at || editingTimer.next_run_at)
                : toLocalTimePart(new Date(Date.now() + 10 * 60000).toISOString());

            const mkRow = (cols) => {
                const r = el('div');
                r.style.cssText = `display:grid;grid-template-columns:${cols};gap:8px;margin-bottom:8px;`;
                return r;
            };
            const mkField = (labelText, inputEl) => {
                const wrap = el('div');
                const lbl = el('label', labelText);
                lbl.style.cssText = 'display:block;font-size:11px;color:var(--text-secondary);margin-bottom:4px;';
                wrap.append(lbl, inputEl);
                return wrap;
            };

            const titleInput = el('input');
            titleInput.type = 'text';
            titleInput.value = editingTimer?.title || '';
            titleInput.placeholder = tr('예: 아침 브리핑, 물 마시기 알림', 'e.g. Morning briefing');
            titleInput.style.cssText = 'width:100%;box-sizing:border-box;';

            const modeSelect = el('select');
            modeSelect.style.cssText = 'width:100%;box-sizing:border-box;';
            [
                ['llm_prompt', tr('LLM 실행 후 반환', 'Run LLM & Deliver Reply')],
                ['direct_message', tr('단순 알림 메시지', 'Direct Reminder Message')]
            ].forEach(([val, txt]) => {
                const o = el('option', txt);
                o.value = val;
                if ((editingTimer?.mode || 'llm_prompt') === val) o.selected = true;
                modeSelect.append(o);
            });

            const r1 = mkRow('1.4fr 1fr');
            r1.append(mkField(tr('제목', 'Title'), titleInput), mkField(tr('실행 방식', 'Mode'), modeSelect));
            formCard.append(r1);

            const dateInput = el('input');
            dateInput.type = 'date';
            dateInput.value = defaultDate;
            dateInput.style.cssText = 'width:100%;box-sizing:border-box;';

            const timeInput = el('input');
            timeInput.type = 'time';
            timeInput.value = defaultTime;
            timeInput.style.cssText = 'width:100%;box-sizing:border-box;';

            const repeatSelect = el('select');
            repeatSelect.style.cssText = 'width:100%;box-sizing:border-box;';
            [
                ['none', tr('반복 없음 (1회)', 'One-shot')],
                ['daily', tr('매일', 'Daily')],
                ['weekly', tr('매주', 'Weekly')],
                ['monthly', tr('매월', 'Monthly')],
                ['interval', tr('주기(분)', 'Interval (min)')]
            ].forEach(([val, txt]) => {
                const o = el('option', txt);
                o.value = val;
                if ((editingTimer?.repeat_type || 'none') === val) o.selected = true;
                repeatSelect.append(o);
            });

            const r2 = mkRow('1fr 0.85fr 1fr');
            r2.append(mkField(tr('날짜', 'Date'), dateInput), mkField(tr('시간', 'Time'), timeInput), mkField(tr('반복 여부', 'Repeat'), repeatSelect));
            formCard.append(r2);

            // Recurrence extra options (weekdays, interval, start/end period)
            const extraBox = el('div');
            extraBox.style.cssText = 'margin-bottom:8px;padding:8px;border-radius:8px;background:rgba(255,255,255,0.02);border:1px dashed var(--border-color);';

            const weekdayWrap = el('div');
            weekdayWrap.style.cssText = 'display:flex;gap:4px;flex-wrap:wrap;margin-bottom:8px;';
            const selectedWeekdays = new Set(Array.isArray(editingTimer?.repeat_weekdays) ? editingTimer.repeat_weekdays : []);
            const dayLabels = language() === 'ko' ? ['일', '월', '화', '수', '목', '금', '토'] : ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat'];
            const wdButtons = dayLabels.map((lbl, idx) => {
                const b = el('button', lbl);
                b.type = 'button';
                const updateStyle = () => {
                    const on = selectedWeekdays.has(idx);
                    b.style.cssText = `padding:3px 8px;border-radius:12px;font-size:11px;cursor:pointer;border:1px solid ${on ? 'var(--accent-color,#58a6ff)' : 'var(--border-color)'};background:${on ? 'rgba(88,166,255,0.22)' : 'transparent'};color:var(--text-color);`;
                };
                updateStyle();
                b.onclick = () => {
                    if (selectedWeekdays.has(idx)) selectedWeekdays.delete(idx);
                    else selectedWeekdays.add(idx);
                    updateStyle();
                };
                weekdayWrap.append(b);
                return b;
            });
            void wdButtons;

            const intervalInput = el('input');
            intervalInput.type = 'number';
            intervalInput.min = '1';
            intervalInput.value = String(editingTimer?.repeat_interval || 1);
            intervalInput.style.cssText = 'width:100%;box-sizing:border-box;';

            const startDateInput = el('input');
            startDateInput.type = 'date';
            startDateInput.value = editingTimer?.start_date || '';
            startDateInput.style.cssText = 'width:100%;box-sizing:border-box;';

            const endDateInput = el('input');
            endDateInput.type = 'date';
            endDateInput.value = editingTimer?.end_date || '';
            endDateInput.style.cssText = 'width:100%;box-sizing:border-box;';

            const rPeriod = mkRow('0.7fr 1fr 1fr');
            const intervalField = mkField(tr('간격 (분/주기)', 'Interval'), intervalInput);
            rPeriod.append(intervalField, mkField(tr('시작일 (기간)', 'Start Date'), startDateInput), mkField(tr('종료일 (기간)', 'End Date'), endDateInput));
            extraBox.append(weekdayWrap, rPeriod);
            formCard.append(extraBox);

            const syncRepeatVisibility = () => {
                const rt = repeatSelect.value;
                extraBox.style.display = rt === 'none' ? 'none' : 'block';
                weekdayWrap.style.display = rt === 'weekly' ? 'flex' : 'none';
            };
            repeatSelect.onchange = syncRepeatVisibility;
            syncRepeatVisibility();

            const promptInput = el('textarea');
            promptInput.rows = 3;
            promptInput.value = editingTimer?.prompt || '';
            promptInput.placeholder = tr(
                '예: 오늘 서울 날씨와 내 구글 캘린더 일정을 요약해서 친절하게 알려줘.',
                'e.g. Summarize today’s weather and my Google Calendar events.'
            );
            promptInput.style.cssText = 'width:100%;box-sizing:border-box;resize:vertical;';
            formCard.append(mkField(tr('LLM에게 요청/반환받을 내용', 'Prompt / Message Content'), promptInput));

            const errorMsg = el('div');
            errorMsg.style.cssText = 'font-size:12px;color:#f85149;margin:6px 0;min-height:16px;';
            formCard.append(errorMsg);

            const btnRow = el('div');
            btnRow.style.cssText = 'display:flex;gap:8px;justify-content:flex-end;margin-top:6px;';
            if (editingTimer) {
                const cancelBtn = el('button', tr('취소', 'Cancel'), 'btn btn-secondary');
                cancelBtn.type = 'button';
                cancelBtn.onclick = () => { editingId = null; renderModalBody(); };
                btnRow.append(cancelBtn);
            }
            const saveBtn = el('button', editingTimer ? tr('스케줄 저장', 'Save Changes') : tr('스케줄 추가', 'Add Schedule'), 'btn btn-primary');
            saveBtn.type = 'button';
            saveBtn.onclick = async () => {
                errorMsg.textContent = '';
                const title = titleInput.value.trim();
                const prompt = promptInput.value.trim();
                const dateVal = dateInput.value.trim();
                const timeVal = timeInput.value.trim() || '09:00';
                if (!title && !prompt) {
                    errorMsg.textContent = tr('제목 또는 요청 내용을 입력하세요.', 'Title or prompt is required.');
                    return;
                }
                if (!dateVal) {
                    errorMsg.textContent = tr('날짜를 선택하세요.', 'Date is required.');
                    return;
                }
                const payload = {
                    title: title || prompt.slice(0, 40),
                    prompt: prompt || title,
                    mode: modeSelect.value,
                    run_at: `${dateVal} ${timeVal}`,
                    repeat_type: repeatSelect.value,
                    repeat_interval: Math.max(1, parseInt(intervalInput.value, 10) || 1),
                    repeat_weekdays: Array.from(selectedWeekdays).sort((a, b) => a - b),
                    start_date: startDateInput.value.trim(),
                    end_date: endDateInput.value.trim()
                };
                saveBtn.disabled = true;
                try {
                    if (editingTimer) {
                        await api.UpdateUserTimer(userId, editingTimer.id, payload);
                    } else {
                        await api.CreateUserTimer(userId, payload);
                    }
                    editingId = null;
                    await fetchAll();
                } catch (e) {
                    errorMsg.textContent = String(e?.message || e);
                } finally {
                    saveBtn.disabled = false;
                }
            };
            btnRow.append(saveBtn);
            formCard.append(btnRow);
            rightCol.append(formCard);

            // --- Schedule List ---
            const filtered = selectedDate ? timers.filter(t => timerMatchesDate(t, selectedDate)) : timers;
            const listCard = el('div');
            listCard.style.cssText = 'display:flex;flex-direction:column;gap:8px;max-height:260px;overflow-y:auto;';
            if (filtered.length === 0) {
                const empty = el('div', tr('등록된 스케줄이 없습니다.', 'No schedules found.'));
                empty.style.cssText = 'font-size:12px;color:var(--text-secondary);text-align:center;padding:18px;border:1px dashed var(--border-color);border-radius:8px;';
                listCard.append(empty);
            } else {
                filtered.forEach(t => {
                    const item = el('div');
                    item.style.cssText = 'padding:10px;border-radius:8px;border:1px solid var(--border-color);background:rgba(255,255,255,0.03);display:flex;flex-direction:column;gap:6px;';
                    const top = el('div');
                    top.style.cssText = 'display:flex;justify-content:space-between;align-items:center;gap:8px;';
                    const titleSpan = el('div', t.title);
                    titleSpan.style.cssText = `font-weight:600;font-size:13px;${t.enabled ? '' : 'opacity:0.5;text-decoration:line-through;'}`;
                    const badge = el('span', describeRecurrence(t, language()));
                    badge.style.cssText = 'font-size:11px;padding:2px 7px;border-radius:10px;background:rgba(88,166,255,0.14);color:var(--accent-color,#58a6ff);flex-shrink:0;';
                    top.append(titleSpan, badge);

                    const metaLine = el('div');
                    metaLine.style.cssText = 'font-size:11px;color:var(--text-secondary);display:flex;gap:10px;flex-wrap:wrap;';
                    metaLine.append(el('span', tr('다음 실행: ', 'Next: ') + formatLocalDateTime(t.next_run_at, language())));
                    if (t.start_date || t.end_date) {
                        metaLine.append(el('span', tr('기간: ', 'Period: ') + `${t.start_date || '~'} ~ ${t.end_date || '~'}`));
                    }

                    const promptPreview = el('div', t.prompt);
                    promptPreview.style.cssText = 'font-size:12px;color:var(--text-color);opacity:0.85;white-space:pre-wrap;word-break:break-word;';

                    const actions = el('div');
                    actions.style.cssText = 'display:flex;gap:6px;justify-content:flex-end;flex-wrap:wrap;';

                    const mkMiniBtn = (label, fn) => {
                        const b = el('button', label, 'btn btn-secondary');
                        b.type = 'button';
                        b.style.cssText = 'padding:4px 9px;font-size:11px;';
                        b.onclick = fn;
                        return b;
                    };

                    actions.append(
                        mkMiniBtn(t.enabled ? tr('일시정지', 'Pause') : tr('활성화', 'Enable'), async () => {
                            await api.UpdateUserTimer(userId, t.id, { enabled: !t.enabled });
                            await fetchAll();
                        }),
                        mkMiniBtn(tr('테스트 실행', 'Run Now'), async (ev) => {
                            const btn = ev.currentTarget;
                            btn.disabled = true;
                            btn.textContent = tr('실행 중...', 'Running...');
                            try {
                                await api.TriggerUserTimerNow(userId, t.id);
                                await fetchAll();
                            } catch (e) {
                                errorMsg.textContent = String(e?.message || e);
                            } finally {
                                btn.disabled = false;
                            }
                        }),
                        mkMiniBtn(tr('수정', 'Edit'), () => {
                            editingId = t.id;
                            renderModalBody();
                        }),
                        mkMiniBtn(tr('삭제', 'Delete'), async () => {
                            const ok = confirmDelete ? await confirmDelete(t) : true;
                            if (!ok) return;
                            await api.DeleteUserTimer(userId, t.id);
                            if (editingId === t.id) editingId = null;
                            await fetchAll();
                        })
                    );

                    item.append(top, metaLine, promptPreview, actions);
                    listCard.append(item);
                });
            }
            rightCol.append(listCard);

            grid.append(calBox, rightCol);
            body.append(grid);
        }

        fetchAll();
    }

    global.DKSTTimerUI = {
        mount,
        toLocalDatePart,
        toLocalTimePart,
        describeRecurrence,
        timerMatchesDate
    };
})(typeof window !== 'undefined' ? window : globalThis);
