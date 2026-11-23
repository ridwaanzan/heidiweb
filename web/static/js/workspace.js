/**
 * HeidiWeb Main Workspace Controller
 * Handles multi-tab state, resizable panels, inline cell editing, row selection,
 * dynamic connection form switching, theme toggle, and keyboard shortcuts.
 */
(function (window, document) {
  window.HeidiWorkspace = {
    connID: '',
    activeDB: '',
    activeSchema: '',
    activeTable: '',

    init: function (connID, db, schema) {
      this.connID = connID || '';
      this.activeDB = db || '';
      this.activeSchema = schema || '';
      this.initTheme();
      this.initSplitters();
      this.initShortcuts();
    },

    initTheme: function () {
      var saved = localStorage.getItem('heidiweb_theme') || 'dark';
      if (saved === 'light') {
        document.documentElement.classList.add('light');
      } else {
        document.documentElement.classList.remove('light');
      }
    },

    toggleTheme: function () {
      var isLight = document.documentElement.classList.toggle('light');
      localStorage.setItem('heidiweb_theme', isLight ? 'light' : 'dark');
    },

    setActiveTabButton: function (tabKey) {
      document.querySelectorAll('[data-workspace-tab]').forEach(function (btn) {
        if (btn.getAttribute('data-workspace-tab') === tabKey) {
          btn.classList.add('bg-slate-800', 'text-emerald-400', 'border-b-2', 'border-emerald-500');
          btn.classList.remove('text-slate-400');
        } else {
          btn.classList.remove('bg-slate-800', 'text-emerald-400', 'border-b-2', 'border-emerald-500');
          btn.classList.add('text-slate-400');
        }
      });
    },

    openObject: function (connID, db, schema, name, isMongo, targetTab) {
      if (window.innerWidth < 768 && window.HeidiUI) {
        window.HeidiUI.toggleWorkspaceSidebar(false);
      }
      this.connID = connID;
      this.activeDB = db;
      this.activeSchema = schema;
      this.activeTable = name;

      var tableBadge = document.getElementById('active-table-badge');
      if (tableBadge) {
        tableBadge.textContent = name;
        tableBadge.classList.remove('hidden');
      }

      // Update Table & Data tab buttons in top workspace tab bar
      var tblStructBtn = document.getElementById('ws-tab-btn-structure');
      var tblDataBtn = document.getElementById('ws-tab-btn-data');

      if (isMongo) {
        if (tblStructBtn) tblStructBtn.classList.add('hidden');
        if (tblDataBtn) {
          tblDataBtn.classList.remove('hidden');
          tblDataBtn.setAttribute('hx-get', '/workspace/' + connID + '/mongo/collection?db=' + encodeURIComponent(db) + '&collection=' + encodeURIComponent(name));
          var lbl = tblDataBtn.querySelector('.tab-title-label');
          if (lbl) lbl.textContent = 'Collection: ' + name;
        }
        this.setActiveTabButton('data');
        window.htmx.ajax('GET', '/workspace/' + connID + '/mongo/collection', {
          target: '#workspace-tab-content',
          values: { db: db, collection: name }
        });
        return;
      }

      if (tblStructBtn) {
        tblStructBtn.classList.remove('hidden');
        tblStructBtn.setAttribute('hx-get', '/workspace/' + connID + '/table/structure?db=' + encodeURIComponent(db) + '&schema=' + encodeURIComponent(schema) + '&table=' + encodeURIComponent(name));
        var sLbl = tblStructBtn.querySelector('.tab-title-label');
        if (sLbl) sLbl.textContent = 'Table: ' + name;
      }
      if (tblDataBtn) {
        tblDataBtn.classList.remove('hidden');
        tblDataBtn.setAttribute('hx-get', '/workspace/' + connID + '/table/data?db=' + encodeURIComponent(db) + '&schema=' + encodeURIComponent(schema) + '&table=' + encodeURIComponent(name));
        var dLbl = tblDataBtn.querySelector('.tab-title-label');
        if (dLbl) dLbl.textContent = 'Data: ' + name;
      }

      var tab = targetTab || 'data';
      this.setActiveTabButton(tab);
      var endpoint = tab === 'structure'
        ? '/workspace/' + connID + '/table/structure'
        : '/workspace/' + connID + '/table/data';

      window.htmx.ajax('GET', endpoint, {
        target: '#workspace-tab-content',
        values: { db: db, schema: schema, table: name }
      });
    },

    // Inline Cell Editing on Double-Click
    startInlineEdit: function (tdEl) {
      if (!tdEl || tdEl.querySelector('input')) return;
      if (tdEl.getAttribute('data-readonly') === 'true') return;

      var connID = tdEl.getAttribute('data-conn-id');
      var db = tdEl.getAttribute('data-db');
      var schema = tdEl.getAttribute('data-schema');
      var table = tdEl.getAttribute('data-table');
      var col = tdEl.getAttribute('data-column');
      var pkJSON = tdEl.getAttribute('data-pk');
      var origVal = tdEl.getAttribute('data-raw-value') || '';
      var isNull = tdEl.getAttribute('data-is-null') === 'true';

      if (!pkJSON || pkJSON === '{}') {
        alert('This table has no Primary Key; inline cell editing requires a Primary Key.');
        return;
      }

      var origHTML = tdEl.innerHTML;
      var input = document.createElement('input');
      input.type = 'text';
      input.value = isNull ? '' : origVal;
      input.placeholder = isNull ? 'NULL' : '';
      input.className = 'w-full bg-slate-950 text-emerald-300 border border-emerald-500 rounded px-1.5 py-0.5 text-xs font-mono focus:outline-none';

      tdEl.innerHTML = '';
      tdEl.appendChild(input);
      input.focus();
      input.select();

      var committed = false;
      function cancelEdit() {
        if (committed) return;
        committed = true;
        tdEl.innerHTML = origHTML;
      }

      function saveEdit() {
        if (committed) return;
        committed = true;
        var newVal = input.value;
        var setNull = newVal.toUpperCase() === 'NULL';
        if (!setNull && newVal === origVal && !isNull) {
          tdEl.innerHTML = origHTML;
          return;
        }

        tdEl.setAttribute('data-raw-value', setNull ? '' : newVal);
        tdEl.setAttribute('data-is-null', setNull ? 'true' : 'false');
        tdEl.innerHTML = setNull
          ? '<span class="px-1.5 py-0.5 rounded bg-slate-800 text-slate-500 italic text-[10px]">NULL</span>'
          : '<span class="text-amber-300 font-medium">' + escapeHTML(newVal) + '</span>';

        window.htmx.ajax('POST', '/workspace/' + connID + '/table/data/update', {
          target: '#toast-container',
          swap: 'innerHTML',
          values: {
            database: db,
            schema: schema,
            table: table,
            pk_json: pkJSON,
            column: col,
            value: setNull ? '' : newVal,
            is_null: setNull ? 'true' : 'false'
          }
        });
      }

      input.addEventListener('keydown', function (e) {
        if (e.key === 'Enter') {
          e.preventDefault();
          saveEdit();
        } else if (e.key === 'Escape') {
          e.preventDefault();
          cancelEdit();
        }
      });
      input.addEventListener('blur', function () {
        saveEdit();
      });
    },

    filterByCell: function (col, val, isNull) {
      var filterInput = document.getElementById('grid-where-input');
      var filterForm = document.getElementById('grid-filter-form');
      if (!filterInput || !filterForm) return;
      if (isNull === 'true') {
        filterInput.value = '"' + col + '" IS NULL';
      } else {
        var safeVal = String(val).replace(/'/g, "''");
        filterInput.value = col + " = '" + safeVal + "'";
      }
      filterForm.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }));
    },

    toggleSelectAllRows: function (masterCheckbox) {
      var boxes = document.querySelectorAll('.grid-row-checkbox');
      boxes.forEach(function (cb) {
        cb.checked = masterCheckbox.checked;
        var tr = cb.closest('tr');
        if (tr) tr.classList.toggle('selected-row', cb.checked);
      });
      this.updateSelectedRowsCounter();
    },

    onRowCheckboxChange: function (cb) {
      var tr = cb.closest('tr');
      if (tr) tr.classList.toggle('selected-row', cb.checked);
      this.updateSelectedRowsCounter();
    },

    updateSelectedRowsCounter: function () {
      var checked = document.querySelectorAll('.grid-row-checkbox:checked');
      var btn = document.getElementById('btn-delete-selected-rows');
      var badge = document.getElementById('selected-rows-count');
      if (badge) badge.textContent = checked.length;
      if (btn) {
        if (checked.length > 0) {
          btn.classList.remove('hidden');
        } else {
          btn.classList.add('hidden');
        }
      }
    },

    deleteSelectedRows: function (connID, db, schema, table) {
      var checked = document.querySelectorAll('.grid-row-checkbox:checked');
      if (checked.length === 0) return;
      if (!window.confirm('Delete ' + checked.length + ' selected row(s) from ' + table + '?')) {
        return;
      }
      var pks = [];
      checked.forEach(function (cb) {
        try {
          pks.push(JSON.parse(cb.value));
        } catch (e) {}
      });
      window.htmx.ajax('POST', '/workspace/' + connID + '/table/data/delete', {
        target: '#workspace-tab-content',
        values: {
          database: db,
          schema: schema,
          table: table,
          pks_json: JSON.stringify(pks)
        }
      });
    },

    // Dynamic Connection Form fields in Session Manager
    onDBTypeChange: function (selectEl) {
      var dbType = selectEl.value;
      var portInput = document.getElementById('conn-port-input');
      var defaultPorts = {
        postgres: 5432,
        mysql: 3306,
        mariadb: 3306,
        oracle: 1521,
        sqlite: 0,
        mongodb: 27017
      };
      if (portInput && defaultPorts[dbType] !== undefined) {
        portInput.value = defaultPorts[dbType];
      }

      document.querySelectorAll('[data-db-field]').forEach(function (el) {
        var allowed = el.getAttribute('data-db-field').split(',');
        if (allowed.indexOf(dbType) !== -1 || allowed.indexOf('all') !== -1) {
          el.classList.remove('hidden');
        } else {
          el.classList.add('hidden');
        }
      });
    },

    // Visual Table Designer: add new column row dynamically
    addDesignerColumnRow: function () {
      var tbody = document.getElementById('designer-columns-tbody');
      if (!tbody) return;
      var idx = tbody.querySelectorAll('tr').length + 1;
      var tr = document.createElement('tr');
      tr.className = 'border-b border-slate-800 hover:bg-slate-800/40';
      tr.innerHTML =
        '<td class="px-2 py-1.5 text-xs text-slate-400 font-mono">' + idx + '</td>' +
        '<td class="px-2 py-1.5"><input type="text" name="col_name[]" placeholder="column_' + idx + '" class="w-full bg-slate-900 border border-slate-700 rounded px-2 py-1 text-xs font-mono text-slate-100"></td>' +
        '<td class="px-2 py-1.5">' +
          '<select name="col_type[]" class="w-full bg-slate-900 border border-slate-700 rounded px-2 py-1 text-xs font-mono text-slate-100">' +
            '<option value="VARCHAR">VARCHAR</option>' +
            '<option value="INTEGER">INTEGER</option>' +
            '<option value="BIGINT">BIGINT</option>' +
            '<option value="TEXT">TEXT</option>' +
            '<option value="BOOLEAN">BOOLEAN</option>' +
            '<option value="REAL">REAL / DECIMAL</option>' +
            '<option value="DATETIME">DATETIME / TIMESTAMP</option>' +
            '<option value="JSON">JSON</option>' +
          '</select>' +
        '</td>' +
        '<td class="px-2 py-1.5"><input type="text" name="col_length[]" placeholder="255" class="w-20 bg-slate-900 border border-slate-700 rounded px-2 py-1 text-xs font-mono text-slate-100"></td>' +
        '<td class="px-2 py-1.5 text-center"><input type="hidden" name="col_nullable[]" value="true"><input type="checkbox" checked onchange="this.previousElementSibling.value = this.checked ? \'true\' : \'false\'" class="rounded border-slate-600"></td>' +
        '<td class="px-2 py-1.5 text-center"><input type="hidden" name="col_pk[]" value="false"><input type="checkbox" onchange="this.previousElementSibling.value = this.checked ? \'true\' : \'false\'" class="rounded border-slate-600"></td>' +
        '<td class="px-2 py-1.5 text-center"><input type="hidden" name="col_autoinc[]" value="false"><input type="checkbox" onchange="this.previousElementSibling.value = this.checked ? \'true\' : \'false\'" class="rounded border-slate-600"></td>' +
        '<td class="px-2 py-1.5"><input type="text" name="col_default[]" placeholder="NULL" class="w-full bg-slate-900 border border-slate-700 rounded px-2 py-1 text-xs font-mono text-slate-100"></td>' +
        '<td class="px-2 py-1.5 text-center"><button type="button" onclick="this.closest(\'tr\').remove()" class="text-rose-400 hover:text-rose-300 text-xs px-1.5">✕</button></td>';
      tbody.appendChild(tr);
    },

    previewCreateTableDDL: function (connID) {
      var form = document.getElementById('create-table-designer-form');
      if (!form) return;
      var fd = new FormData(form);
      fd.set('preview_only', 'true');
      fetch('/workspace/' + connID + '/table/create', {
        method: 'POST',
        body: fd
      })
        .then(function (r) { return r.json(); })
        .then(function (data) {
          var box = document.getElementById('create-table-ddl-preview');
          if (box) {
            box.textContent = data.ddl || data.error || '-- No DDL generated';
          }
        });
    },

    initSplitters: function () {
      var vSplitter = document.getElementById('sidebar-splitter');
      var sidebar = document.getElementById('workspace-sidebar');
      if (vSplitter && sidebar) {
        var draggingV = false;
        vSplitter.addEventListener('mousedown', function () {
          draggingV = true;
          vSplitter.classList.add('dragging');
          document.body.style.userSelect = 'none';
        });
        document.addEventListener('mousemove', function (e) {
          if (!draggingV) return;
          var newW = Math.max(200, Math.min(520, e.clientX));
          sidebar.style.width = newW + 'px';
        });
        document.addEventListener('mouseup', function () {
          if (draggingV) {
            draggingV = false;
            vSplitter.classList.remove('dragging');
            document.body.style.userSelect = '';
          }
        });
      }

      var hSplitter = document.getElementById('sqllog-splitter');
      var logPanel = document.getElementById('workspace-sqllog-panel');
      if (hSplitter && logPanel) {
        var draggingH = false;
        hSplitter.addEventListener('mousedown', function () {
          draggingH = true;
          hSplitter.classList.add('dragging');
          document.body.style.userSelect = 'none';
        });
        document.addEventListener('mousemove', function (e) {
          if (!draggingH) return;
          var newH = Math.max(80, Math.min(360, window.innerHeight - e.clientY));
          logPanel.style.height = newH + 'px';
        });
        document.addEventListener('mouseup', function () {
          if (draggingH) {
            draggingH = false;
            hSplitter.classList.remove('dragging');
            document.body.style.userSelect = '';
          }
        });
      }
    },

    initShortcuts: function () {
      var self = this;
      document.addEventListener('keydown', function (e) {
        if (e.key === 'F5') {
          e.preventDefault();
          document.body.dispatchEvent(new CustomEvent('refreshSidebarTree', { bubbles: true }));
        } else if (e.key === 'Escape') {
          var modal = document.getElementById('global-modal-container');
          if (modal) modal.innerHTML = '';
        } else if (e.altKey && (e.key === 'q' || e.key === 'Q')) {
          e.preventDefault();
          var qBtn = document.getElementById('ws-tab-btn-query');
          if (qBtn) qBtn.click();
        }
      });
    }
  };

  function escapeHTML(str) {
    return String(str)
      .replace(/&/g, '&amp;')
      .replace(/</g, '&lt;')
      .replace(/>/g, '&gt;')
      .replace(/"/g, '&quot;');
  }
})(window, document);
