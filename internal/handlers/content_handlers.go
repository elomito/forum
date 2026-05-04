package handlers

import (
	"encoding/json"
	"errors"
	"html/template"
	"net/http"
	"strconv"

	"forum/backend/internal/dto"

	"forum/backend/internal/middleware"
	"forum/backend/internal/models"
	"forum/backend/internal/services"
)

type ContentHandler struct {
	UserService     UserServicer
	SessionService  SessionServicer
	PostService     PostServicer
	CommentService  CommentServicer
	ReactionService ReactionServicer
}

func (h *ContentHandler) getUserByID(userID int) *models.User {
	if h == nil || h.UserService == nil {
		return nil
	}
	user, _ := h.UserService.GetUserByID(userID)
	return user
}

func (h *ContentHandler) HandleHome(w http.ResponseWriter, r *http.Request) error {
	// Parse query parameters for filtering
	categoryIDStr := r.URL.Query().Get("category")
	filterType := r.URL.Query().Get("filter") // "myposts" or "liked"

	var categoryID int
	if categoryIDStr != "" {
		id, err := strconv.Atoi(categoryIDStr)
		if err == nil && id > 0 {
			categoryID = id
		}
	}

	// Get user from context first (if using auth middleware), otherwise check session cookie
	var user *models.User
	var userID int
	userIDCtx, ok := middleware.GetUserID(r.Context())
	if !ok {
		// No user in context, check for session cookie (for public routes)
		cookie, err := r.Cookie("session_token")
		if err == nil && cookie.Value != "" {
			// Validate the session
			id, validSession := h.SessionService.ValidateSession(cookie.Value)
			if validSession && id > 0 {
				userID = id
				ok = true
			}
		}
	} else {
		userID = userIDCtx
		ok = true
	}

	if ok && userID > 0 {
		user, _ = h.UserService.GetMe(userID)
	}

	// Fetch posts based on filter
	var posts []models.Post
	var err error
	switch filterType {
	case "myposts":
		if userID <= 0 {
			// Redirect to all posts if not logged in
			posts, err = h.PostService.GetAllPosts()
		} else {
			posts, err = h.UserService.GetMePosts(userID)
		}
	case "liked":
		if userID <= 0 {
			// Redirect to all posts if not logged in
			posts, err = h.PostService.GetAllPosts()
		} else {
			posts, err = h.UserService.GetMeLikes(userID)
		}
	default:
		if categoryID > 0 {
			posts, err = h.PostService.GetPostsByCategory(categoryID)
		} else {
			posts, err = h.PostService.GetAllPosts()
		}
	}

	if err != nil {
		return err
	}

	categories, err := h.PostService.GetAllCategories()
	if err != nil {
		return err
	}

	// Enrich posts with author information so the template can render user details.
	postDTOs := make([]dto.Post, len(posts))
	for i, post := range posts {
		author := h.getUserByID(post.UserID)
		postDTOs[i] = dto.ToPostWithAuthor(&post, author)
	}

	tmpl, err := template.ParseFiles("templates/index.html")
	if err != nil {
		return err
	}

	data := struct {
		User               *models.User
		Posts              []dto.Post
		Categories         []models.Category
		SelectedCategoryID int
		CurrentFilter      string
	}{
		User:               user,
		Posts:              postDTOs,
		Categories:         categories,
		SelectedCategoryID: categoryID,
		CurrentFilter:      filterType,
	}

	return safeTemplateExecute(w, tmpl, "index", data)
}

// HandleShowPost serves the HTML page for a single post (public; actions depend on session).
func (h *ContentHandler) HandleShowPost(w http.ResponseWriter, r *http.Request) error {
	postID, err := getURLParamInt(r, "id")
	if err != nil {
		return err
	}

	post, err := h.PostService.GetPostByID(postID)
	if err != nil {
		var nf *services.NotFoundError
		if errors.As(err, &nf) {
			return services.NewNotFoundError("Post not found")
		}
		return err
	}

	var user *models.User
	var userID int
	userIDCtx, ok := middleware.GetUserID(r.Context())
	if !ok {
		cookie, cerr := r.Cookie("session_token")
		if cerr == nil && cookie.Value != "" {
			id, valid := h.SessionService.ValidateSession(cookie.Value)
			if valid && id > 0 {
				userID = id
				ok = true
			}
		}
	} else {
		userID = userIDCtx
		ok = true
	}
	if ok && userID > 0 {
		user, _ = h.UserService.GetMe(userID)
	}

	author := h.getUserByID(post.UserID)
	postDTO := dto.ToPostWithAuthor(post, author)

	comments, err := h.CommentService.GetCommentsByPostID(postID)
	if err != nil {
		return err
	}
	commentDTOs := make([]dto.Comment, len(comments))
	for i := range comments {
		cAuthor := h.getUserByID(comments[i].UserID)
		commentDTOs[i] = dto.ToCommentWithAuthor(&comments[i], cAuthor)
	}

	tmpl, err := template.ParseFiles("templates/post.html")
	if err != nil {
		return err
	}

	data := struct {
		User     *models.User
		Post     dto.Post
		Comments []dto.Comment
	}{
		User:     user,
		Post:     postDTO,
		Comments: commentDTOs,
	}

	return safeTemplateExecute(w, tmpl, "post", data)
}

// --- Posts ---

func (h *ContentHandler) HandleGetPosts(w http.ResponseWriter, r *http.Request) error {
	posts, err := h.PostService.GetAllPosts()
	if err != nil {
		return err
	}

	// Enrich posts with author information
	dtos := make([]dto.Post, len(posts))
	for i, post := range posts {
		author := h.getUserByID(post.UserID)
		dtos[i] = dto.ToPostWithAuthor(&post, author)
	}

	writeSuccess(w, http.StatusOK, "posts retrieved successfully", dtos)
	return nil
}

func (h *ContentHandler) HandleCreatePost(w http.ResponseWriter, r *http.Request) error {
	userID, ok := middleware.GetUserID(r.Context())
	if !ok || userID <= 0 {
		return services.NewValidationError("invalid user ID in context")
	}

	var req struct {
		Title       string `json:"title"`
		Content     string `json:"content"`
		ImagePath   string `json:"image_path"`
		CategoryIDs []int  `json:"category_ids"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		return services.NewValidationError("invalid request body")
	}

	post, err := h.PostService.CreatePost(&models.Post{
		UserID:      userID,
		Title:       req.Title,
		Content:     req.Content,
		ImagePath:   req.ImagePath,
		CategoryIDs: req.CategoryIDs,
	})
	if err != nil {
		return err
	}

	writeSuccess(w, http.StatusCreated, "post created successfully", dto.ToPost(post))
	return nil
}

func (h *ContentHandler) HandleGetPost(w http.ResponseWriter, r *http.Request) error {
	postID, err := getURLParamInt(r, "id")
	if err != nil {
		return err
	}

	post, err := h.PostService.GetPostByID(postID)
	if err != nil {
		return err
	}

	author := h.getUserByID(post.UserID)
	writeSuccess(w, http.StatusOK, "post retrieved successfully", dto.ToPostWithAuthor(post, author))
	return nil
}

func (h *ContentHandler) HandleUpdatePost(w http.ResponseWriter, r *http.Request) error {
	userID, ok := middleware.GetUserID(r.Context())
	if !ok || userID <= 0 {
		return services.NewValidationError("invalid user ID in context")
	}

	postID, err := getURLParamInt(r, "id")
	if err != nil {
		return err
	}

	var req struct {
		Title       string `json:"title"`
		Content     string `json:"content"`
		ImagePath   string `json:"image_path"`
		CategoryIDs []int  `json:"category_ids"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		return services.NewValidationError("invalid request body")
	}

	post, err := h.PostService.UpdatePost(&models.Post{
		ID:          postID,
		UserID:      userID,
		Title:       req.Title,
		Content:     req.Content,
		ImagePath:   req.ImagePath,
		CategoryIDs: req.CategoryIDs,
	})
	if err != nil {
		return err
	}

	writeSuccess(w, http.StatusOK, "post updated successfully", dto.ToPost(post))
	return nil
}

func (h *ContentHandler) HandleDeletePost(w http.ResponseWriter, r *http.Request) error {
	userID, ok := middleware.GetUserID(r.Context())
	if !ok || userID <= 0 {
		return services.NewValidationError("invalid user ID in context")
	}

	postID, err := getURLParamInt(r, "id")
	if err != nil {
		return err
	}

	if err := h.PostService.DeletePost(postID, userID); err != nil {
		return err
	}

	w.WriteHeader(http.StatusNoContent)
	return nil
}

// --- Comments ---

func (h *ContentHandler) HandleGetPostComments(w http.ResponseWriter, r *http.Request) error {
	postID, err := getURLParamInt(r, "id")
	if err != nil {
		return err
	}

	comments, err := h.CommentService.GetCommentsByPostID(postID)
	if err != nil {
		return err
	}

	out := make([]dto.Comment, len(comments))
	for i := range comments {
		author := h.getUserByID(comments[i].UserID)
		out[i] = dto.ToCommentWithAuthor(&comments[i], author)
	}
	writeSuccess(w, http.StatusOK, "comments retrieved successfully", out)
	return nil
}

func (h *ContentHandler) HandleCreateComment(w http.ResponseWriter, r *http.Request) error {
	userID, ok := middleware.GetUserID(r.Context())
	if !ok || userID <= 0 {
		return services.NewValidationError("invalid user ID in context")
	}

	postID, err := getURLParamInt(r, "id")
	if err != nil {
		return err
	}

	var req struct {
		Content string `json:"content"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		return services.NewValidationError("invalid request body")
	}

	comment, err := h.CommentService.CreateComment(&models.Comment{
		PostID:  postID,
		UserID:  userID,
		Content: req.Content,
	})
	if err != nil {
		return err
	}

	writeSuccess(w, http.StatusCreated, "comment created successfully", dto.ToComment(comment))
	return nil
}

func (h *ContentHandler) HandleUpdateComment(w http.ResponseWriter, r *http.Request) error {
	userID, ok := middleware.GetUserID(r.Context())
	if !ok || userID <= 0 {
		return services.NewValidationError("invalid user ID in context")
	}

	commentID, err := getURLParamInt(r, "id")
	if err != nil {
		return err
	}

	var req struct {
		Content string `json:"content"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		return services.NewValidationError("invalid request body")
	}

	comment, err := h.CommentService.UpdateComment(&models.Comment{
		ID:      commentID,
		UserID:  userID,
		Content: req.Content,
	})
	if err != nil {
		return err
	}

	writeSuccess(w, http.StatusOK, "comment updated successfully", dto.ToComment(comment))
	return nil
}

func (h *ContentHandler) HandleDeleteComment(w http.ResponseWriter, r *http.Request) error {
	userID, ok := middleware.GetUserID(r.Context())
	if !ok || userID <= 0 {
		return services.NewValidationError("invalid user ID in context")
	}

	commentID, err := getURLParamInt(r, "id")
	if err != nil {
		return err
	}

	if err := h.CommentService.DeleteComment(commentID, userID); err != nil {
		return err
	}

	w.WriteHeader(http.StatusNoContent)
	return nil
}

// --- Reactions ---

func (h *ContentHandler) HandleReactToPost(w http.ResponseWriter, r *http.Request) error {
	userID, ok := middleware.GetUserID(r.Context())
	if !ok || userID <= 0 {
		return services.NewValidationError("invalid user ID in context")
	}

	postID, err := getURLParamInt(r, "id")
	if err != nil {
		return err
	}

	var req struct {
		ReactionType string `json:"reaction_type"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		return services.NewValidationError("invalid request body")
	}

	post, err := h.ReactionService.ReactToPost(userID, postID, req.ReactionType)
	if err != nil {
		return err
	}

	writeSuccess(w, http.StatusOK, "post reaction recorded successfully", dto.ToPost(post))
	return nil
}

func (h *ContentHandler) HandleRemovePostReaction(w http.ResponseWriter, r *http.Request) error {
	userID, ok := middleware.GetUserID(r.Context())
	if !ok || userID <= 0 {
		return services.NewValidationError("invalid user ID in context")
	}

	postID, err := getURLParamInt(r, "id")
	if err != nil {
		return err
	}

	post, err := h.ReactionService.RemovePostReaction(userID, postID)
	if err != nil {
		return err
	}

	writeSuccess(w, http.StatusOK, "post reaction removed successfully", dto.ToPost(post))
	return nil
}

func (h *ContentHandler) HandleReactToComment(w http.ResponseWriter, r *http.Request) error {
	userID, ok := middleware.GetUserID(r.Context())
	if !ok || userID <= 0 {
		return services.NewValidationError("invalid user ID in context")
	}

	commentID, err := getURLParamInt(r, "id")
	if err != nil {
		return err
	}

	var req struct {
		ReactionType string `json:"reaction_type"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		return services.NewValidationError("invalid request body")
	}

	comment, err := h.ReactionService.ReactToComment(userID, 0, commentID, req.ReactionType)
	if err != nil {
		return err
	}

	writeSuccess(w, http.StatusOK, "comment reaction recorded successfully", dto.ToComment(comment))
	return nil
}

func (h *ContentHandler) HandleRemoveCommentReaction(w http.ResponseWriter, r *http.Request) error {
	userID, ok := middleware.GetUserID(r.Context())
	if !ok || userID <= 0 {
		return services.NewValidationError("invalid user ID in context")
	}

	commentID, err := getURLParamInt(r, "id")
	if err != nil {
		return err
	}

	comment, err := h.ReactionService.RemoveCommentReaction(userID, commentID)
	if err != nil {
		return err
	}

	writeSuccess(w, http.StatusOK, "comment reaction removed successfully", dto.ToComment(comment))
	return nil
}
