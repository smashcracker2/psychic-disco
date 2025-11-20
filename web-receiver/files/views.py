from pathlib import Path

from django.shortcuts import render, redirect, get_object_or_404
from django.contrib.auth.decorators import login_required
from django.http import FileResponse, Http404

from .models import File, ReceivedFile
from .forms import FileForm

@login_required
def file_list(request):
    files = File.objects.filter(owner=request.user).order_by('-uploaded_at')
    return render(request, 'files/file_list.html', {'files': files})

@login_required
def upload_file(request):
    if request.method == 'POST':
        form = FileForm(request.POST, request.FILES)
        if form.is_valid():
            file_instance = form.save(commit=False)
            file_instance.owner = request.user
            file_instance.save()
            return redirect('dashboard')
    else:
        form = FileForm()
    return render(request, 'files/upload.html', {'form': form})


@login_required
def delete_file(request, pk):
    file_instance = get_object_or_404(File, pk=pk, owner=request.user)
    if request.method == 'POST':
        file_instance.file.delete(save=False)
        file_instance.delete()
    return redirect('dashboard')


@login_required
def download_file(request, pk):
    file_instance = get_object_or_404(File, pk=pk, owner=request.user)
    if not file_instance.file:
        raise Http404("File not found")
    response = FileResponse(file_instance.file.open('rb'), as_attachment=True, filename=file_instance.original_name)
    return response


@login_required
def download_received_file(request, pk):
    received = get_object_or_404(ReceivedFile, pk=pk, owner=request.user)
    file_path = Path(received.storage_path)
    if not file_path.exists():
        raise Http404("File not found")
    return FileResponse(file_path.open('rb'), as_attachment=True, filename=received.original_name)
