//nolint:wrapcheck // Domain errors are returned unwrapped: their text is user-visible.
package application

import (
	"context"

	treeerrors "iworkflow/internal/modules/project_tree/domain/errors"
	"iworkflow/internal/modules/project_tree/domain/models"
	"iworkflow/internal/modules/project_tree/domain/ports/outbound"
)

// ReadProjectImage reads one image file of a workspace or task project.
type ReadProjectImage struct {
	roots  outbound.WorkspaceRootPort
	images outbound.ImageReaderPort
	remote outbound.RemoteImagePort
}

// NewReadProjectImage builds the use case. remote reads the images of a task on an irelay node; it may be nil.
func NewReadProjectImage(roots outbound.WorkspaceRootPort, images outbound.ImageReaderPort, remote outbound.RemoteImagePort) *ReadProjectImage {
	return &ReadProjectImage{roots: roots, images: images, remote: remote}
}

// Execute resolves the project root, then reads the image at relative. A root on a node is read through the node.
func (u *ReadProjectImage) Execute(ctx context.Context, scope models.ProjectScope, relative string) (models.ProjectImage, error) {
	root, err := u.roots.Resolve(ctx, scope)
	if err != nil {
		return models.ProjectImage{}, err
	}
	if root.NodeID != "" {
		contentType, err := u.nodeImageType(relative)
		if err != nil {
			return models.ProjectImage{}, err
		}
		image, err := u.remote.ReadImage(ctx, scope, relative)
		if err != nil {
			return models.ProjectImage{}, err
		}
		image.ContentType = contentType
		return image, nil
	}
	return u.images.ReadImage(ctx, root.Path, relative)
}

// Check resolves the project root and reports why the image at relative cannot be shown, without reading it.
func (u *ReadProjectImage) Check(ctx context.Context, scope models.ProjectScope, relative string) error {
	root, err := u.roots.Resolve(ctx, scope)
	if err != nil {
		return err
	}
	if root.NodeID != "" {
		if _, err := u.nodeImageType(relative); err != nil {
			return err
		}
		return u.remote.CheckImage(ctx, scope, relative)
	}
	return u.images.CheckImage(ctx, root.Path, relative)
}

// nodeImageType validates an image path of a node root, the way the local reader does before it reads: the extension
// must name an image, and the path must be a valid relative path. It also rejects a bound-less node root.
func (u *ReadProjectImage) nodeImageType(relative string) (string, error) {
	contentType, ok := models.ImageContentType(relative)
	if !ok {
		return "", treeerrors.NotAFile(relative)
	}
	if err := validateNodeFile(relative); err != nil {
		return "", err
	}
	if u.remote == nil {
		return "", noNodeAccess()
	}
	return contentType, nil
}
