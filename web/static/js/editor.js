/**
 * HeidiWeb SQL & MongoDB Query Console Editor with Context-Aware Autocomplete
 */
(function (window, document) {
  var SQL_KEYWORDS = [
    'SELECT', 'FROM', 'WHERE', 'JOIN', 'LEFT JOIN', 'INNER JOIN', 'RIGHT JOIN',
    'GROUP BY', 'ORDER BY', 'HAVING', 'LIMIT', 'OFFSET', 'INSERT INTO', 'VALUES',
    'UPDATE', 'SET', 'DELETE FROM', 'CREATE TABLE', 'ALTER TABLE', 'DROP TABLE',
    'TRUNCATE TABLE', 'DISTINCT', 'COUNT(*)', 'SUM', 'AVG', 'MIN', 'MAX',
    'COALESCE', 'CASE WHEN', 'THEN', 'ELSE', 'END', 'AND', 'OR', 'NOT NULL',
    'PRIMARY KEY', 'FOREIGN KEY', 'REFERENCES', 'EXPLAIN', 'ASC', 'DESC'
  ];

  var MONGO_KEYWORDS = [
    '"$match"', '"$group"', '"$sort"', '"$project"', '"$lookup"', '"$unwind"',
    '"$limit"', '"$skip"', '"$set"', '"$gt"', '"$gte"', '"$lt"', '"$lte"',
    '"$in"', '"$nin"', '"$regex"', '"$sum"', '"$avg"'
  ];

  window.HeidiEditor = {
    schemaDict: {},

    initConsole: function (schemaJSON) {
      if (schemaJSON && typeof schemaJSON === 'object') {
        this.schemaDict = schemaJSON;
      } else if (typeof schemaJSON === 'string' && schemaJSON) {
        try {
          this.schemaDict = JSON.parse(schemaJSON);
        } catch (e) {
          this.schemaDict = {};
        }
      }

      var textarea = document.getElementById('sql-query-textarea');
      if (!textarea || textarea.__heidiBound) return;
      textarea.__heidiBound = true;

      var self = this;
      textarea.addEventListener('keydown', function (e) {
        // F9 or Ctrl+Enter / Cmd+Enter runs the query
        if (e.key === 'F9' || ((e.ctrlKey || e.metaKey) && e.key === 'Enter')) {
          e.preventDefault();
          self.runQuery(false);
          return;
        }
        // Tab inserts 2 spaces
        if (e.key === 'Tab') {
          e.preventDefault();
          var start = textarea.selectionStart;
          var end = textarea.selectionEnd;
          textarea.value = textarea.value.substring(0, start) + '  ' + textarea.value.substring(end);
          textarea.selectionStart = textarea.selectionEnd = start + 2;
        }
      });

      textarea.addEventListener('input', function () {
        self.updateLineNumbers(textarea);
        self.showSuggestions(textarea);
      });

      this.updateLineNumbers(textarea);
    },

    updateLineNumbers: function (textarea) {
      var gutter = document.getElementById('sql-editor-gutter');
      if (!gutter || !textarea) return;
      var lines = (textarea.value || '').split('\n').length;
      var nums = [];
      for (var i = 1; i <= Math.max(lines, 10); i++) {
        nums.push(i);
      }
      gutter.textContent = nums.join('\n');
    },

    showSuggestions: function (textarea) {
      var box = document.getElementById('sql-autocomplete-box');
      if (!box) return;

      var pos = textarea.selectionStart;
      var before = textarea.value.slice(0, pos);
      var match = before.match(/([a-zA-Z0-9_$."]+)$/);
      if (!match || match[1].length < 2) {
        box.classList.add('hidden');
        return;
      }

      var token = match[1];
      var lowerToken = token.toLowerCase();
      var candidates = [];

      // If table.col syntax
      if (token.indexOf('.') !== -1) {
        var parts = token.split('.');
        var tblPrefix = parts[0].replace(/"|`/g, '');
        var colPrefix = (parts[1] || '').toLowerCase();
        var cols = this.schemaDict[tblPrefix] || [];
        cols.forEach(function (c) {
          if (c.toLowerCase().indexOf(colPrefix) === 0) {
            candidates.push({ label: tblPrefix + '.' + c, kind: 'column' });
          }
        });
      } else {
        var self = this;
        Object.keys(this.schemaDict).forEach(function (tbl) {
          if (tbl.toLowerCase().indexOf(lowerToken) !== -1) {
            candidates.push({ label: tbl, kind: 'table' });
          }
          (self.schemaDict[tbl] || []).forEach(function (col) {
            if (col.toLowerCase().indexOf(lowerToken) !== -1) {
              candidates.push({ label: col, kind: 'column (' + tbl + ')' });
            }
          });
        });

        SQL_KEYWORDS.concat(MONGO_KEYWORDS).forEach(function (kw) {
          if (kw.toLowerCase().indexOf(lowerToken) === 0) {
            candidates.push({ label: kw, kind: 'keyword' });
          }
        });
      }

      if (candidates.length === 0) {
        box.classList.add('hidden');
        return;
      }

      var topItems = candidates.slice(0, 8);
      box.innerHTML = '';
      topItems.forEach(function (item) {
        var btn = document.createElement('button');
        btn.type = 'button';
        btn.className = 'w-full text-left px-3 py-1.5 text-xs hover:bg-emerald-500/20 flex items-center justify-between border-b border-slate-800 last:border-0';
        btn.innerHTML = '<span class="font-mono text-slate-100">' + item.label + '</span>' +
          '<span class="text-[10px] text-slate-400 uppercase ml-3">' + item.kind + '</span>';
        btn.addEventListener('click', function () {
          var startIdx = pos - token.length;
          textarea.value = textarea.value.slice(0, startIdx) + item.label + textarea.value.slice(pos);
          textarea.focus();
          textarea.selectionStart = textarea.selectionEnd = startIdx + item.label.length;
          box.classList.add('hidden');
        });
        box.appendChild(btn);
      });
      box.classList.remove('hidden');
    },

    runQuery: function (selectionOnly, actionType) {
      var form = document.getElementById('sql-query-form');
      var textarea = document.getElementById('sql-query-textarea');
      if (!form || !textarea) return;

      var fullVal = textarea.value;
      var selStart = textarea.selectionStart;
      var selEnd = textarea.selectionEnd;
      var selectedText = (selEnd > selStart) ? fullVal.substring(selStart, selEnd).trim() : '';

      var actionInput = document.getElementById('sql-query-action');
      if (actionInput) {
        actionInput.value = actionType || 'execute';
      }

      if (selectionOnly && selectedText) {
        var orig = textarea.value;
        textarea.value = selectedText;
        window.htmx.ajax('POST', form.getAttribute('hx-post'), {
          target: '#workspace-tab-content',
          values: {
            database: form.querySelector('[name="database"]').value,
            schema: form.querySelector('[name="schema"]').value,
            query: selectedText,
            action: actionType || 'execute'
          }
        }).finally(function () {
          var newTa = document.getElementById('sql-query-textarea');
          if (newTa) newTa.value = orig;
        });
        return;
      }

      window.htmx.ajax('POST', form.getAttribute('hx-post'), {
        target: '#workspace-tab-content',
        values: {
          database: form.querySelector('[name="database"]').value,
          schema: form.querySelector('[name="schema"]').value,
          query: fullVal,
          action: actionType || 'execute'
        }
      });
    },

    formatSQL: function () {
      var textarea = document.getElementById('sql-query-textarea');
      if (!textarea) return;
      var raw = textarea.value.trim();
      if (!raw) return;

      // If JSON (MongoDB command/pipeline), pretty-print JSON
      if (raw.charAt(0) === '{' || raw.charAt(0) === '[') {
        try {
          textarea.value = JSON.stringify(JSON.parse(raw), null, 2);
          this.updateLineNumbers(textarea);
          return;
        } catch (e) {}
      }

      var formatted = raw
        .replace(/\s+/g, ' ')
        .replace(/\s+(FROM|WHERE|LEFT JOIN|INNER JOIN|RIGHT JOIN|JOIN|GROUP BY|ORDER BY|HAVING|LIMIT|OFFSET|VALUES|SET)\s+/gi, function (_, kw) {
          return '\n' + kw.toUpperCase() + ' ';
        })
        .replace(/^(SELECT|INSERT INTO|UPDATE|DELETE FROM|CREATE TABLE|ALTER TABLE|EXPLAIN)\b/i, function (m) {
          return m.toUpperCase();
        });
      textarea.value = formatted;
      this.updateLineNumbers(textarea);
    },

    loadSnippet: function (text) {
      var textarea = document.getElementById('sql-query-textarea');
      if (!textarea) return;
      textarea.value = text;
      this.updateLineNumbers(textarea);
      textarea.focus();
    }
  };
})(window, document);
