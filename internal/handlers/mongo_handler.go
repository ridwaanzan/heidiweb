package handlers

import (
	"net/http"
	"strconv"
	"strings"

	"database-manager/internal/middleware"
	"database-manager/internal/models"
	"database-manager/internal/services"

	"github.com/gin-gonic/gin"
)

// MongoHandler handles MongoDB Collection Explorer, Dual-View Document Grid/JSON, Schema Sampler, Indexes, and Aggregations.
type MongoHandler struct {
	gridSvc     *services.DataGridService
	explorerSvc *services.ExplorerService
}

// NewMongoHandler creates a new MongoHandler.
func NewMongoHandler(gridSvc *services.DataGridService, explorerSvc *services.ExplorerService) *MongoHandler {
	return &MongoHandler{
		gridSvc:     gridSvc,
		explorerSvc: explorerSvc,
	}
}

// View renders the MongoDB Collection Explorer tab (Table View, JSON View, Inferred Schema, Indexes, Aggregation).
func (h *MongoHandler) View(c *gin.Context) {
	sess := middleware.GetActiveSession(c)
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "50"))
	viewMode := c.DefaultQuery("view_mode", "table")

	params := models.MongoFindParams{
		Database:    c.Query("db"),
		Collection:  c.Query("collection"),
		FilterJSON:  c.Query("filter"),
		ProjectJSON: c.Query("project"),
		SortJSON:    c.Query("sort"),
		Page:        page,
		PageSize:    pageSize,
		ViewMode:    viewMode,
	}

	res, err := h.gridSvc.FindMongoDocuments(c.Request.Context(), sess.Config.ID, params)
	indexes, _ := h.gridSvc.ListMongoIndexes(c.Request.Context(), sess.Config.ID, params.Database, params.Collection)

	data := gin.H{
		"Session":    sess.Config,
		"ActiveDB":   params.Database,
		"Collection": params.Collection,
		"Result":     res,
		"Indexes":    indexes,
		"ViewMode":   viewMode,
	}
	if err != nil {
		data["FlashError"] = err.Error()
		if res == nil {
			data["Result"] = &models.DocumentGridResult{
				Database:    params.Database,
				Collection:  params.Collection,
				FilterJSON:  params.FilterJSON,
				ProjectJSON: params.ProjectJSON,
				SortJSON:    params.SortJSON,
				Page:        1,
				PageSize:    pageSize,
				TotalPages:  1,
				ViewMode:    viewMode,
			}
		}
	}
	c.HTML(http.StatusOK, "tab_mongo_data.tmpl", data)
}

// InsertDocument inserts a new BSON document from JSON into the collection.
func (h *MongoHandler) InsertDocument(c *gin.Context) {
	sess := middleware.GetActiveSession(c)
	dbName := c.PostForm("database")
	collection := c.PostForm("collection")
	docJSON := c.PostForm("doc_json")

	insertedID, err := h.gridSvc.InsertMongoDocument(c.Request.Context(), sess.Config.ID, dbName, collection, docJSON)
	h.renderUpdatedCollection(c, sess, dbName, collection, "table", insertedID, err, "Document inserted with _id: "+insertedID)
}

// UpdateDocument updates an existing document by _id.
func (h *MongoHandler) UpdateDocument(c *gin.Context) {
	sess := middleware.GetActiveSession(c)
	dbName := c.PostForm("database")
	collection := c.PostForm("collection")
	idStr := c.PostForm("id")
	docJSON := c.PostForm("doc_json")

	err := h.gridSvc.UpdateMongoDocument(c.Request.Context(), sess.Config.ID, dbName, collection, idStr, docJSON)
	h.renderUpdatedCollection(c, sess, dbName, collection, c.DefaultPostForm("view_mode", "json"), idStr, err, "Document "+idStr+" updated.")
}

// DeleteDocument deletes one or more documents by _id.
func (h *MongoHandler) DeleteDocument(c *gin.Context) {
	sess := middleware.GetActiveSession(c)
	dbName := c.PostForm("database")
	collection := c.PostForm("collection")
	idStr := strings.TrimSpace(c.PostForm("id"))

	_, err := h.gridSvc.DeleteMongoDocuments(c.Request.Context(), sess.Config.ID, dbName, collection, []string{idStr})
	h.renderUpdatedCollection(c, sess, dbName, collection, c.DefaultPostForm("view_mode", "table"), idStr, err, "Document "+idStr+" deleted.")
}

// Aggregate executes a MongoDB Aggregation Pipeline JSON array and displays the output documents.
func (h *MongoHandler) Aggregate(c *gin.Context) {
	sess := middleware.GetActiveSession(c)
	dbName := c.PostForm("database")
	collection := c.PostForm("collection")
	pipelineJSON := c.PostForm("pipeline_json")

	res, err := h.gridSvc.RunMongoAggregation(c.Request.Context(), sess.Config.ID, dbName, collection, pipelineJSON)
	indexes, _ := h.gridSvc.ListMongoIndexes(c.Request.Context(), sess.Config.ID, dbName, collection)

	data := gin.H{
		"Session":      sess.Config,
		"ActiveDB":     dbName,
		"Collection":   collection,
		"Result":       res,
		"Indexes":      indexes,
		"ViewMode":     "json",
		"PipelineJSON": pipelineJSON,
	}
	if err != nil {
		data["FlashError"] = err.Error()
	} else {
		data["FlashMessage"] = "Aggregation pipeline executed."
	}
	c.HTML(http.StatusOK, "tab_mongo_data.tmpl", data)
}

// CreateIndex creates a new index on a MongoDB collection.
func (h *MongoHandler) CreateIndex(c *gin.Context) {
	sess := middleware.GetActiveSession(c)
	dbName := c.PostForm("database")
	collection := c.PostForm("collection")
	keysJSON := c.PostForm("keys_json")
	idxName := c.PostForm("index_name")
	unique := c.PostForm("unique") == "on" || c.PostForm("unique") == "true"

	err := h.gridSvc.CreateMongoIndex(c.Request.Context(), sess.Config.ID, dbName, collection, keysJSON, unique, idxName)
	h.renderUpdatedCollection(c, sess, dbName, collection, "indexes", "", err, "Index created.")
}

// DropIndex drops an index from a MongoDB collection.
func (h *MongoHandler) DropIndex(c *gin.Context) {
	sess := middleware.GetActiveSession(c)
	dbName := c.PostForm("database")
	collection := c.PostForm("collection")
	idxName := c.PostForm("index_name")

	err := h.gridSvc.DropMongoIndex(c.Request.Context(), sess.Config.ID, dbName, collection, idxName)
	h.renderUpdatedCollection(c, sess, dbName, collection, "indexes", "", err, "Index "+idxName+" dropped.")
}

// CreateCollection creates a new MongoDB collection.
func (h *MongoHandler) CreateCollection(c *gin.Context) {
	sess := middleware.GetActiveSession(c)
	dbName := c.PostForm("database")
	collection := strings.TrimSpace(c.PostForm("collection"))

	err := h.gridSvc.CreateMongoCollection(c.Request.Context(), sess.Config.ID, dbName, collection)
	bundle, _ := h.explorerSvc.GetDatabaseBundle(c.Request.Context(), sess.Config.ID, dbName, dbName)
	data := gin.H{
		"Session":      sess.Config,
		"ActiveDB":     dbName,
		"ActiveSchema": dbName,
		"DBBundle":     bundle,
	}
	if err != nil {
		data["FlashError"] = err.Error()
	} else {
		data["FlashMessage"] = "Collection '" + collection + "' created."
		c.Header("HX-Trigger", "refreshSidebarTree, sqlLogUpdated")
	}
	c.HTML(http.StatusOK, "tab_database.tmpl", data)
}

// DropCollection drops a MongoDB collection.
func (h *MongoHandler) DropCollection(c *gin.Context) {
	sess := middleware.GetActiveSession(c)
	dbName := c.PostForm("database")
	collection := strings.TrimSpace(c.PostForm("collection"))

	err := h.gridSvc.DropMongoCollection(c.Request.Context(), sess.Config.ID, dbName, collection)
	bundle, _ := h.explorerSvc.GetDatabaseBundle(c.Request.Context(), sess.Config.ID, dbName, dbName)
	data := gin.H{
		"Session":      sess.Config,
		"ActiveDB":     dbName,
		"ActiveSchema": dbName,
		"DBBundle":     bundle,
	}
	if err != nil {
		data["FlashError"] = err.Error()
	} else {
		data["FlashMessage"] = "Collection '" + collection + "' dropped."
		c.Header("HX-Trigger", "refreshSidebarTree, sqlLogUpdated")
	}
	c.HTML(http.StatusOK, "tab_database.tmpl", data)
}

func (h *MongoHandler) renderUpdatedCollection(c *gin.Context, sess *services.ActiveSession, dbName, collection, viewMode, _ string, opErr error, okMsg string) {
	res, _ := h.gridSvc.FindMongoDocuments(c.Request.Context(), sess.Config.ID, models.MongoFindParams{
		Database:   dbName,
		Collection: collection,
		Page:       1,
		PageSize:   50,
		ViewMode:   viewMode,
	})
	indexes, _ := h.gridSvc.ListMongoIndexes(c.Request.Context(), sess.Config.ID, dbName, collection)

	data := gin.H{
		"Session":    sess.Config,
		"ActiveDB":   dbName,
		"Collection": collection,
		"Result":     res,
		"Indexes":    indexes,
		"ViewMode":   viewMode,
	}
	if opErr != nil {
		data["FlashError"] = opErr.Error()
	} else {
		data["FlashMessage"] = okMsg
	}
	c.HTML(http.StatusOK, "tab_mongo_data.tmpl", data)
}
