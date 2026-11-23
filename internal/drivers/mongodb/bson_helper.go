package mongodb

import (
	"encoding/json"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
)

// ParseBSONFilter parses an Extended JSON or relaxed JSON string into a bson.D filter/sort/projection.
func ParseBSONFilter(rawJSON string) (bson.D, error) {
	if rawJSON == "" || rawJSON == "{}" {
		return bson.D{}, nil
	}
	var doc bson.D
	if err := bson.UnmarshalExtJSON([]byte(rawJSON), false, &doc); err != nil {
		// Fallback to standard JSON map
		var m map[string]any
		if jsonErr := json.Unmarshal([]byte(rawJSON), &m); jsonErr != nil {
			return nil, fmt.Errorf("invalid MongoDB JSON filter: %w", err)
		}
		for k, v := range m {
			if k == "_id" {
				if s, ok := v.(string); ok {
					if oid, oidErr := primitive.ObjectIDFromHex(s); oidErr == nil {
						v = oid
					}
				}
			}
			doc = append(doc, bson.E{Key: k, Value: v})
		}
	}
	return doc, nil
}

// ParseIDValue converts an _id string to primitive.ObjectID if it is a 24-hex ObjectId, or keeps it as string.
func ParseIDValue(idStr string) any {
	if oid, err := primitive.ObjectIDFromHex(idStr); err == nil {
		return oid
	}
	return idStr
}

// BSONTypeName returns a human-readable BSON type name for Dynamic Schema Sampling.
func BSONTypeName(v any) string {
	if v == nil {
		return "Null"
	}
	switch v.(type) {
	case primitive.ObjectID:
		return "ObjectId"
	case string:
		return "String"
	case int, int32:
		return "Int32"
	case int64:
		return "Int64"
	case float32, float64:
		return "Double"
	case primitive.Decimal128:
		return "Decimal128"
	case bool:
		return "Boolean"
	case primitive.DateTime, time.Time:
		return "Date"
	case bson.A, []any:
		return "Array"
	case bson.M, bson.D, map[string]any:
		return "Object"
	case primitive.Binary:
		return "BinData"
	default:
		return fmt.Sprintf("%T", v)
	}
}

// FormatBSONValue formats a single BSON field value for the Table Grid View.
func FormatBSONValue(v any) string {
	if v == nil {
		return "null"
	}
	switch val := v.(type) {
	case primitive.ObjectID:
		return val.Hex()
	case primitive.DateTime:
		return val.Time().UTC().Format(time.RFC3339)
	case time.Time:
		return val.UTC().Format(time.RFC3339)
	case bson.M, bson.D, bson.A, map[string]any, []any:
		b, err := bson.MarshalExtJSON(bson.M{"v": val}, false, false)
		if err == nil {
			var wrapper map[string]json.RawMessage
			if json.Unmarshal(b, &wrapper) == nil {
				return string(wrapper["v"])
			}
		}
		jb, _ := json.Marshal(val)
		return string(jb)
	default:
		return fmt.Sprintf("%v", val)
	}
}

// MarshalDocJSON converts a bson.M document into compact and pretty JSON strings.
func MarshalDocJSON(doc bson.M) (string, string) {
	clean := normalizeBSONMap(doc)
	compact, err := json.Marshal(clean)
	if err != nil {
		compact = []byte("{}")
	}
	pretty, err := json.MarshalIndent(clean, "", "  ")
	if err != nil {
		pretty = compact
	}
	return string(compact), string(pretty)
}

func normalizeBSONMap(m bson.M) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = normalizeBSONVal(v)
	}
	return out
}

func normalizeBSONVal(v any) any {
	switch val := v.(type) {
	case primitive.ObjectID:
		return val.Hex()
	case primitive.DateTime:
		return val.Time().UTC().Format(time.RFC3339)
	case bson.M:
		return normalizeBSONMap(val)
	case bson.D:
		m := make(map[string]any, len(val))
		for _, e := range val {
			m[e.Key] = normalizeBSONVal(e.Value)
		}
		return m
	case bson.A:
		arr := make([]any, len(val))
		for i, item := range val {
			arr[i] = normalizeBSONVal(item)
		}
		return arr
	default:
		return val
	}
}
