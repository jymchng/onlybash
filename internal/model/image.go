package model

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/lazyregexp"
)

// Image is a picture sent with a tool result or a prompt (PRD-073). Data is
// base64. It is kept out of JSON and of printed values, so that no log or event holds it.
type Image struct {
	MediaType string `json:"media_type"`
	Data      string `json:"-"`
}

// String describes the image without its data.
func (i Image) String() string { return "[" + i.MediaType + "]" }

// GoString is String, for %#v.
func (i Image) GoString() string { return i.String() }

func (i Image) dataURL() string { return "data:" + i.MediaType + ";base64," + i.Data }

// PDFType is the media type of an Image that is a whole PDF file. Only
// Anthropic's API gets one.
const PDFType = "application/pdf"

// What a request says in the place of an image that is left out.
const (
	noVisionText     = "[image: this model cannot see images]"
	imageRefusedText = "[image: the provider refused it]"
	pdfRefusedText   = "[PDF file: the provider refused it; look at its pages with view_image and pages, or get its text with pdftotext]"
	pdfNotTakenText  = "[PDF file: this provider does not take one whole; look at its pages with view_image and pages, such as \"1-5\"]"
)

// noVision are the endpoints and models that take no images, as they said
// themselves: no list of models is kept.
var noVision Lessons[bool]

func visionKey(cfg ProviderConfig, name string) string {
	return cfg.Name + "\x00" + cfg.BaseURL + "\x00" + name
}

// RefusedImages are the provider's models that have refused images.
func RefusedImages(cfg ProviderConfig) (names []string) {
	return noVision.keys(visionKey(cfg, ""))
}

// withoutRefusedImages runs call with req, and once more with text in the
// place of its images when the server refuses the request because of them. A
// refusal comes before any text, so nothing is streamed twice.
func withoutRefusedImages(ctx context.Context, cfg ProviderConfig, req Request, call func(Request) (*Response, error)) (*Response, error) {
	if !hasImages(req.Messages) {
		return call(req)
	}
	name := req.Model
	if name == "" {
		name = cfg.Model
	}
	key := visionKey(cfg, name)
	if _, blind := noVision.Of(ctx, key); blind {
		req.Messages = imagesAsText(req.Messages, noVisionText)
		return call(req)
	}
	resp, err := call(req)
	if pdfRefusal(err) {
		if msgs := withoutPDF(req.Messages, pdfRefusedText); msgs != nil {
			req.Messages = msgs
			if resp, err = call(req); !hasImages(msgs) {
				return resp, err
			}
		}
	}
	refused, blind := imageRefusal(err)
	if !refused {
		return resp, err
	}
	text := imageRefusedText
	if blind {
		text = noVisionText
	}
	req.Messages = imagesAsText(req.Messages, text)
	resp, err = call(req)
	if err == nil && blind {
		noVision.Learn(ctx, key, true, &Lesson{Kind: LessonImages, Provider: cfg.displayName(), Model: name})
	}
	return resp, err
}

// imageRefusal reports whether err refuses a request for its images, and
// whether the model takes none at all (blind) rather than not these ones.
func imageRefusal(err error) (refused, blind bool) {
	if err == nil {
		return false, false
	}
	msg := strings.ToLower(err.Error())
	if !errors.Is(err, ErrInvalidRequest) && !unsupportedImageInput(msg) {
		return false, false
	}
	switch {
	case takesNoImages.MatchString(msg):
		return true, true
	case strings.Contains(msg, "image"):
		return true, false // this picture, or for a reason that is not known
	case strings.Contains(msg, "must be a string"), strings.Contains(msg, "expected a string"):
		// A server that knows text only, refusing the list an image is in.
		return true, true
	case strings.Contains(msg, "supported content blocks are"):
		// A gateway that lists what it takes, and no image is among it.
		return true, true
	}
	return false, false
}

// takesNoImages are the words of a refusal for a model without eyes. Any other
// one that speaks of an image may be about that picture: its format, that it
// could not be fetched, that its type is not what the request says.
var takesNoImages = lazyregexp.New(`(?:not|n't|that|not currently) (?:support|accept|take)s? (?:the |any )?(?:vision\b|multimodal|image (?:input|content|understanding)|images?(?:[.,;:!"')}]|$| (?:for|with|by) ))|(?:image (?:input|content)s?|images|image_url|vision) (?:is|are) (?:not (?:supported|enabled|available|allowed)|only supported by certain)|not a (?:multimodal|vision) model|at most 0 image|unknown variant .?image|data required for image input`)

// unsupportedImageInput recognises llama.cpp's answer for a model without
// vision, which comes with status 500.
func unsupportedImageInput(body string) bool {
	return strings.Contains(strings.ToLower(body), "image input is not supported")
}

// pdfRefusal reports whether err refuses a request for a PDF file in it.
func pdfRefusal(err error) bool {
	if err == nil || !errors.Is(err, ErrInvalidRequest) {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "pdf") || strings.Contains(msg, "document")
}

// withoutPDF is msgs with text for each PDF file, nil when there is none.
func withoutPDF(msgs []Message, text string) (out []Message) {
	for i, m := range msgs {
		isPDF := func(img Image) bool { return img.MediaType == PDFType }
		if !slices.ContainsFunc(m.Images, isPDF) {
			continue
		}
		if out == nil {
			out = slices.Clone(msgs)
		}
		for _, img := range m.Images {
			if isPDF(img) {
				out[i].Content = JoinLine(out[i].Content, text)
			}
		}
		out[i].Images = slices.DeleteFunc(slices.Clone(m.Images), isPDF)
	}
	return out
}

func hasImages(msgs []Message) bool {
	for _, m := range msgs {
		if len(m.Images) > 0 {
			return true
		}
	}
	return false
}

// imagesAsText is msgs with text for each image.
func imagesAsText(msgs []Message, text string) []Message {
	out := append([]Message(nil), msgs...)
	for i := range out {
		for range out[i].Images {
			out[i].Content = JoinLine(out[i].Content, text)
		}
		out[i].Images = nil
	}
	return out
}

// JoinLine adds line to content on a line of its own.
func JoinLine(content, line string) string {
	if content == "" {
		return line
	}
	return content + "\n" + line
}

// base64Run is a stretch of text no message has, but an echoed image does.
var base64Run = lazyregexp.New(`[A-Za-z0-9+/=]{200,}`)

// withoutData cuts file data out of a provider's error text: some servers
// repeat the request they refuse.
//
//go:noinline
func withoutData(s string) string { return base64Run.ReplaceAllString(s, "[data]") }
